package api

import (
	"fmt"
	"net/http"

	"github.com/rhisijmuiden/netflow-server/internal/store"
)

func (s *Server) retention(w http.ResponseWriter, r *http.Request) {
	tables, disk, err := s.st.Usage(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"retention": s.st.Retention(), "tables": tables, "disk": disk})
}

func (s *Server) saveRetention(w http.ResponseWriter, r *http.Request) {
	var req store.Retention
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := req.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.st.SetRetention(r.Context(), req); err != nil {
		s.audit(r, "", "retention_saved", "", err.Error(), false)
		s.fail(w, err)
		return
	}
	s.audit(r, "", "retention_saved", "", fmt.Sprintf("flows %dd, hourly %dd, minute %dd, alerts %dd, audit %dd",
		req.FlowsDays, req.HourlyDays, req.MinuteDays, req.AlertsDays, req.AuditDays), true)
	s.retention(w, r)
}
