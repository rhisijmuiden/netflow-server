// Package api serves the JSON API and the embedded web UI.
package api

import (
	"crypto/subtle"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/rhisijmuiden/netflow-server/internal/collector"
	"github.com/rhisijmuiden/netflow-server/internal/config"
	"github.com/rhisijmuiden/netflow-server/internal/store"
	"github.com/rhisijmuiden/netflow-server/internal/version"
)

// Server wires HTTP handlers to the collector and store.
type Server struct {
	cfg     config.Config
	col     *collector.Collector
	st      *store.Store
	ui      fs.FS
	log     *slog.Logger
	started time.Time
}

// New creates the HTTP handler.
func New(cfg config.Config, col *collector.Collector, st *store.Store, ui fs.FS, log *slog.Logger) http.Handler {
	s := &Server{cfg: cfg, col: col, st: st, ui: ui, log: log, started: time.Now()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/info", s.info)
	mux.HandleFunc("GET /api/overview", s.overview)
	mux.HandleFunc("GET /api/exporters", s.exporters)
	mux.HandleFunc("GET /api/ip/{ip}", s.ip)
	mux.HandleFunc("GET /api/ip/{ip}/flows", s.ipFlows)
	mux.Handle("/", spa(ui))
	return s.auth(securityHeaders(mux))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// auth protects everything except /api/health with HTTP basic auth.
func (s *Server) auth(next http.Handler) http.Handler {
	user := []byte(s.cfg.HTTP.AdminUser)
	pass := []byte(s.cfg.HTTP.AdminPassword)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" || len(pass) == 0 {
			next.ServeHTTP(w, r)
			return
		}
		u, p, ok := r.BasicAuth()
		if !ok || subtle.ConstantTimeCompare([]byte(u), user) != 1 || subtle.ConstantTimeCompare([]byte(p), pass) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="Netflow Server", charset="UTF-8"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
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
		"retention_days": s.cfg.ClickHouse.RetentionDays,
	})
}

func window(r *http.Request) time.Duration { return store.ParseRange(r.URL.Query().Get("range")) }

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	ov, err := s.st.Overview(r.Context(), window(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ov)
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
	rep, err := s.st.IP(r.Context(), a, window(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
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
	rows, err := s.st.Flows(r.Context(), a, peer, window(r), limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	if r.URL.Query().Get("format") == "csv" {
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
