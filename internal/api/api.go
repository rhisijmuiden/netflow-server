// Package api serves the JSON API and the embedded web UI.
package api

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/rhisijmuiden/netflow-server/internal/auth"
	"github.com/rhisijmuiden/netflow-server/internal/collector"
	"github.com/rhisijmuiden/netflow-server/internal/config"
	"github.com/rhisijmuiden/netflow-server/internal/detect"
	"github.com/rhisijmuiden/netflow-server/internal/dnslog"
	"github.com/rhisijmuiden/netflow-server/internal/geo"
	"github.com/rhisijmuiden/netflow-server/internal/intel"
	"github.com/rhisijmuiden/netflow-server/internal/notify"
	"github.com/rhisijmuiden/netflow-server/internal/rdns"
	"github.com/rhisijmuiden/netflow-server/internal/store"
	"github.com/rhisijmuiden/netflow-server/internal/unifi"
	"github.com/rhisijmuiden/netflow-server/internal/version"
)

// Server wires HTTP handlers to the collector and store.
type Server struct {
	cfg     config.Config
	col     *collector.Collector
	st      *store.Store
	auth    *auth.Manager
	geo     *geo.DB
	names   *rdns.Cache
	intel   *intel.DB
	det     *detect.Engine
	notify  *notify.Notifier
	unifi   *unifi.Directory
	dns     *dnslog.Logger
	ui      fs.FS
	log     *slog.Logger
	started time.Time
}

// Deps are the services the API reads from.
type Deps struct {
	Collector *collector.Collector
	Store     *store.Store
	Auth      *auth.Manager
	Geo       *geo.DB
	Intel     *intel.DB
	Detect    *detect.Engine
	Notify    *notify.Notifier
	UniFi     *unifi.Directory
	DNS       *dnslog.Logger
	UI        fs.FS
}

// New creates the HTTP handler.
func New(cfg config.Config, d Deps, log *slog.Logger) http.Handler {
	s := &Server{cfg: cfg, col: d.Collector, st: d.Store, auth: d.Auth, geo: d.Geo, intel: d.Intel, det: d.Detect, notify: d.Notify, unifi: d.UniFi, dns: d.DNS,
		names: rdns.New(), ui: d.UI, log: log, started: time.Now()}
	ui := d.UI
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("GET /api/auth/me", s.me)
	mux.HandleFunc("POST /api/auth/password", s.changePassword)
	mux.HandleFunc("GET /api/info", s.info)
	mux.HandleFunc("GET /api/overview", s.overview)
	mux.HandleFunc("GET /api/exporters", s.exporters)
	mux.HandleFunc("GET /api/ip/{ip}", s.ip)
	mux.HandleFunc("GET /api/ip/{ip}/flows", s.ipFlows)
	mux.HandleFunc("GET /api/mac/{mac}", s.macHistory)
	mux.HandleFunc("GET /api/timeline/{ip}", s.timeline)
	mux.HandleFunc("GET /api/audit", s.auditLog)
	mux.HandleFunc("GET /api/settings/retention", s.retention)
	mux.HandleFunc("PUT /api/settings/retention", s.saveRetention)
	mux.HandleFunc("GET /api/alerts", s.alerts)
	mux.HandleFunc("GET /api/alerts/counts", s.alertCounts)
	mux.HandleFunc("POST /api/alerts/ack", s.ackAlerts)
	mux.HandleFunc("GET /api/intel", s.intelStatus)
	mux.HandleFunc("GET /api/settings/notify", s.notifySettings)
	mux.HandleFunc("PUT /api/settings/notify", s.saveNotify)
	mux.HandleFunc("POST /api/settings/notify/test", s.testNotify)
	mux.HandleFunc("GET /api/settings/unifi", s.unifiSettings)
	mux.HandleFunc("PUT /api/settings/unifi", s.saveUnifi)
	mux.HandleFunc("POST /api/settings/unifi/test", s.testUnifi)
	mux.HandleFunc("GET /api/settings/dnslog", s.dnsSettings)
	mux.HandleFunc("PUT /api/settings/dnslog", s.saveDNS)
	mux.Handle("/", spa(ui))
	return securityHeaders(s.requireSession(mux))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.log.Error("api", "err", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) info(w http.ResponseWriter, r *http.Request) {
	written, failed := s.st.Stats()
	branch := "main"
	if s.cfg.Channel == "test" {
		branch = "test"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":           "Netflow Server",
		"version":        version.Version,
		"commit":         version.Commit,
		"build_date":     version.Date,
		"channel":        s.cfg.Channel,
		"branch":         branch,
		"go":             runtime.Version(),
		"uptime_secs":    int(time.Since(s.started).Seconds()),
		"collector":      s.cfg.Collector.Listen,
		"flows_written":  written,
		"flows_failed":   failed,
		"flows_dropped":  s.col.Dropped(),
		"retention_days": s.st.Retention().FlowsDays,
		"geoip_ready":    s.geo.Ready(),
		"intel_feeds":    len(s.intel.Statuses()),
	})
}

// filter reads range, proto and port from the query string. proto takes a
// number or tcp, udp, icmp; port is matched as source or destination port.
func filter(r *http.Request) (store.Filter, bool) {
	q := r.URL.Query()
	f := store.NewFilter(store.ParseRange(q.Get("range")))
	if v := strings.ToLower(strings.TrimSpace(q.Get("proto"))); v != "" {
		named := map[string]uint8{"icmp": 1, "tcp": 6, "udp": 17, "gre": 47, "esp": 50, "icmpv6": 58, "sctp": 132}
		p, ok := named[v]
		if !ok {
			n, err := strconv.ParseUint(v, 10, 8)
			if err != nil {
				return f, false
			}
			p = uint8(n)
		}
		f.Proto = &p
	}
	if v := strings.TrimSpace(q.Get("port")); v != "" {
		n, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return f, false
		}
		port := uint16(n)
		f.Port = &port
	}
	return f, true
}

func (s *Server) filterOrFail(w http.ResponseWriter, r *http.Request) (store.Filter, bool) {
	f, ok := filter(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid protocol or port"})
	}
	return f, ok
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	f, ok := s.filterOrFail(w, r)
	if !ok {
		return
	}
	ov, err := s.st.Overview(r.Context(), f)
	if err != nil {
		s.fail(w, err)
		return
	}
	resp := struct {
		store.Overview
		Geo          GeoMap               `json:"geo"`
		Countries    []Share              `json:"countries"`
		ASNs         []Share              `json:"asns"`
		AllCountries []Share              `json:"all_countries"`
		CountryHosts map[string][]HostVol `json:"country_hosts"`
		HomeCountry  string               `json:"home_country,omitempty"`
	}{Overview: ov, HomeCountry: strings.ToUpper(s.cfg.GeoIP.HomeCountry)}
	addrs := make([]string, 0, 2*len(ov.Top))
	for _, t := range ov.Top {
		addrs = append(addrs, t.Src, t.Dst)
	}
	resp.Geo = s.geoFor(addrs...)
	if s.geo.Ready() {
		// The 5000 busiest addresses cover nearly all traffic; grouping them
		// in Go avoids loading the GeoIP data into ClickHouse.
		top, err := s.st.RemoteAddrs(r.Context(), f, 5000)
		if err != nil {
			s.fail(w, err)
			return
		}
		vols := make([]addrVol, len(top))
		for i, v := range top {
			vols[i] = addrVol{addr: v.Addr, bytes: v.Bytes, flows: v.Flows, out: v.OutBytes, in: v.InBytes}
		}
		resp.Countries, resp.ASNs = s.shares(vols, 10)
		resp.AllCountries, _ = s.shares(vols, 250)
		resp.CountryHosts = s.countryHosts(vols, 6)
		var hosts []string
		for _, list := range resp.CountryHosts {
			for _, h := range list {
				hosts = append(hosts, h.Addr)
			}
		}
		names := s.geoFor(hosts...)
		for cc, list := range resp.CountryHosts {
			for i := range list {
				list[i].Host = names[list[i].Addr].Host
			}
			resp.CountryHosts[cc] = list
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) exporters(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.col.Exporters())
}

func parseIP(w http.ResponseWriter, v string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(strings.TrimSpace(v))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid IP address"})
		return netip.Addr{}, false
	}
	return a.Unmap(), true
}

func (s *Server) ip(w http.ResponseWriter, r *http.Request) {
	a, ok := parseIP(w, r.PathValue("ip"))
	if !ok {
		return
	}
	f, ok := s.filterOrFail(w, r)
	if !ok {
		return
	}
	rep, err := s.st.IP(r.Context(), a, f)
	if err != nil {
		s.fail(w, err)
		return
	}
	resp := struct {
		store.IPReport
		Self      AddrInfo        `json:"self"`
		Geo       GeoMap          `json:"geo"`
		Countries []Share         `json:"countries"`
		Devices   []store.Binding `json:"devices"`
		// Domains this device looked up (local address), or the names that
		// resolved to this address (internet address). Needs the DNS log.
		Domains []store.Domain `json:"domains"`
	}{IPReport: rep, Domains: []store.Domain{}}
	if rep.Flows > 0 {
		if resp.Devices, err = s.st.IPDevices(r.Context(), a, f); err != nil {
			s.fail(w, err)
			return
		}
	}
	resp.Self = s.geoFor(a.String())[a.String()]
	if s.dns.Settings().Enabled {
		if resp.Self.Private {
			resp.Domains, err = s.st.ClientDomains(r.Context(), a, f, 100)
		} else {
			resp.Domains, err = s.st.AddrDomains(r.Context(), a, f, 50)
		}
		if err != nil {
			s.log.Warn("dns domains", "err", err)
			resp.Domains = []store.Domain{}
		}
	}
	addrs := make([]string, len(rep.TopPeers))
	vols := map[netip.Addr]*addrVol{}
	for i, p := range rep.TopPeers {
		addrs[i] = p.Addr
		pa, err := netip.ParseAddr(p.Addr)
		if err != nil {
			continue
		}
		if vols[pa] == nil {
			vols[pa] = &addrVol{addr: pa}
		}
		vols[pa].bytes += p.BytesIn + p.BytesOut
		vols[pa].flows += p.Flows
	}
	resp.Geo = s.geoFor(addrs...)
	if s.geo.Ready() {
		list := make([]addrVol, 0, len(vols))
		for _, v := range vols {
			list = append(list, *v)
		}
		resp.Countries, _ = s.shares(list, 8)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) ipFlows(w http.ResponseWriter, r *http.Request) {
	a, ok := parseIP(w, r.PathValue("ip"))
	if !ok {
		return
	}
	var peer *netip.Addr
	if p := r.URL.Query().Get("peer"); p != "" {
		pa, ok := parseIP(w, p)
		if !ok {
			return
		}
		peer = &pa
	}
	limit := 200
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 && l <= 5000 {
		limit = l
	}
	f, ok := s.filterOrFail(w, r)
	if !ok {
		return
	}
	rows, err := s.st.Flows(r.Context(), a, peer, f, limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	if r.URL.Query().Get("format") == "csv" {
		s.audit(r, "", "flows_exported", a.String(), fmt.Sprintf("%d flows", len(rows)), true)
		writeCSV(w, a, rows)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

// spa serves the built UI and falls back to index.html for client routes.
func spa(ui fs.FS) http.Handler {
	files := http.FileServer(http.FS(ui))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(ui, p); err != nil {
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			files.ServeHTTP(w, r2)
			return
		}
		files.ServeHTTP(w, r)
	})
}

func (s *Server) macHistory(w http.ResponseWriter, r *http.Request) {
	mac, ok := store.ParseMAC(r.PathValue("mac"))
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid MAC address"})
		return
	}
	f, ok := s.filterOrFail(w, r)
	if !ok {
		return
	}
	list, err := s.st.MACHistory(r.Context(), mac, f)
	if err != nil {
		s.fail(w, err)
		return
	}
	addrs := make([]string, len(list))
	for i, b := range list {
		addrs[i] = b.Addr
	}
	out := map[string]any{
		"mac":       store.FormatMAC(mac),
		"addresses": list,
		"geo":       s.geoFor(addrs...),
	}
	if n, ok := s.unifi.ByMAC(store.FormatMAC(mac)); ok {
		out["name"] = n.Name
	}
	writeJSON(w, http.StatusOK, out)
}
