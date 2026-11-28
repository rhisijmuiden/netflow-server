package api

import (
	"net/http"
	"strings"

	"github.com/rhisijmuiden/netflow-server/internal/dnslog"
)

type dnsView struct {
	dnslog.Settings
	Status dnslog.Status `json:"status"`
	// ServerAddr is this machine's address as the browser reached it, to
	// fill in as DNS server on the router.
	ServerAddr string `json:"server_addr"`
}

func (s *Server) dnsSettings(w http.ResponseWriter, r *http.Request) {
	if s.dns == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "dns log unavailable"})
		return
	}
	host := r.Host
	if i := strings.LastIndex(host, ":"); i > 0 && !strings.HasSuffix(host, "]") {
		host = host[:i]
	}
	writeJSON(w, http.StatusOK, dnsView{Settings: s.dns.Settings(), Status: s.dns.Status(),
		ServerAddr: strings.Trim(host, "[]")})
}

func (s *Server) saveDNS(w http.ResponseWriter, r *http.Request) {
	var req dnslog.Settings
	if s.dns == nil || !decodeJSON(w, r, &req) {
		return
	}
	detail := strings.Join(req.Upstreams, ", ")
	if err := s.dns.Save(r.Context(), req); err != nil {
		s.audit(r, "", "dnslog_saved", req.Listen, err.Error(), false)
		// Settings are stored even when the port could not be opened; show
		// the error and the status together.
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.log.Info("dns log settings saved", "enabled", req.Enabled)
	s.audit(r, "", "dnslog_saved", req.Listen, detail, true)
	s.dnsSettings(w, r)
}
