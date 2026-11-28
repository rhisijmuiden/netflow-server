package api

import (
	"context"
	"net/http"
	"time"

	"github.com/rhisijmuiden/netflow-server/internal/unifi"
)

type unifiView struct {
	unifi.Settings
	HasKey bool         `json:"has_key"`
	Status unifi.Status `json:"status"`
}

func (s *Server) unifiSettings(w http.ResponseWriter, r *http.Request) {
	if s.unifi == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "unifi unavailable"})
		return
	}
	set := s.unifi.Settings()
	v := unifiView{Settings: set, HasKey: set.APIKey != "", Status: s.unifi.Status()}
	v.APIKey = ""
	writeJSON(w, http.StatusOK, v)
}

// mergeUnifi keeps the stored API key when the form leaves it empty.
func (s *Server) mergeUnifi(req unifi.Settings) unifi.Settings {
	if req.APIKey == "" {
		req.APIKey = s.unifi.Settings().APIKey
	}
	return req
}

func (s *Server) saveUnifi(w http.ResponseWriter, r *http.Request) {
	var req unifi.Settings
	if s.unifi == nil || !decodeJSON(w, r, &req) {
		return
	}
	if err := s.unifi.Save(s.mergeUnifi(req)); err != nil {
		s.audit(r, "", "unifi_saved", req.URL, err.Error(), false)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.log.Info("unifi settings saved", "enabled", req.Enabled)
	s.audit(r, "", "unifi_saved", req.URL, "", true)
	// Give the first sync a moment so the page shows its result.
	time.Sleep(1500 * time.Millisecond)
	s.unifiSettings(w, r)
}

func (s *Server) testUnifi(w http.ResponseWriter, r *http.Request) {
	var req unifi.Settings
	if s.unifi == nil || !decodeJSON(w, r, &req) {
		return
	}
	set := s.mergeUnifi(req)
	set.Enabled = true
	if err := set.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	st := s.unifi.Sync(ctx, set)
	s.audit(r, "", "unifi_test", set.URL, st.Error, st.OK)
	if !st.OK {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": st.Error})
		return
	}
	writeJSON(w, http.StatusOK, st)
}
