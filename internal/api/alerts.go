package api

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/rhisijmuiden/netflow-server/internal/store"
)

var alertKinds = map[string]bool{"threat": true, "port_scan": true, "host_scan": true, "beacon": true,
	"new_device": true, "new_country": true, "new_asn": true, "upload_spike": true}

func alertRange(v string) time.Duration {
	switch strings.ToLower(v) {
	case "90d":
		return 90 * 24 * time.Hour
	case "1h", "24h", "30d":
		return store.ParseRange(v)
	default:
		return 7 * 24 * time.Hour
	}
}

// alerts lists alerts: ?range=24h|7d|30d|90d&kind=&severity=&state=open|all&ip=
func (s *Server) alerts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	to := time.Now().UTC()
	aq := store.AlertQuery{From: to.Add(-alertRange(q.Get("range"))), To: to.Add(time.Minute), Limit: 1000}
	if k := q.Get("kind"); k != "" {
		if !alertKinds[k] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown kind"})
			return
		}
		aq.Kind = k
	}
	switch sev := q.Get("severity"); sev {
	case "", "info":
	case "warning", "critical":
		aq.Severity = sev
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown severity"})
		return
	}
	aq.Unacked = q.Get("state") != "all"
	if ip := strings.TrimSpace(q.Get("ip")); ip != "" {
		a, err := netip.ParseAddr(ip)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid ip"})
			return
		}
		aq.IP = a.Unmap().String()
	}
	list, err := s.st.Alerts(r.Context(), aq)
	if err != nil {
		s.fail(w, err)
		return
	}
	if list == nil {
		list = []store.Alert{}
	}
	var addrs []string
	for _, a := range list {
		for _, v := range []string{a.Src, a.Dst} {
			if v != "" {
				addrs = append(addrs, v)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"alerts": list, "geo": s.geoFor(addrs...)})
}

// alertCounts feeds the badge in the menu.
func (s *Server) alertCounts(w http.ResponseWriter, r *http.Request) {
	c, err := s.st.AlertCounts(r.Context(), time.Now().Add(-90*24*time.Hour))
	if err != nil {
		s.fail(w, err)
		return
	}
	out := map[string]any{"open": c}
	if s.det != nil {
		learning, until := s.det.Learning()
		out["learning"], out["learning_until"] = learning, until
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) ackAlerts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs   []string `json:"ids"`
		Acked *bool    `json:"acked"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > 2000 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ids: 1 to 2000 required"})
		return
	}
	acked := true
	if req.Acked != nil {
		acked = *req.Acked
	}
	user := "admin"
	if sess, ok := s.auth.Check(sessionToken(r)); ok {
		user = sess.User
	}
	n, err := s.st.AckAlerts(r.Context(), req.IDs, user, acked)
	if err != nil {
		s.fail(w, err)
		return
	}
	action := "alerts_handled"
	if !acked {
		action = "alerts_reopened"
	}
	target := req.IDs[0]
	if len(req.IDs) > 1 {
		target = fmt.Sprintf("%d alerts", len(req.IDs))
	}
	s.audit(r, user, action, target, "", true)
	writeJSON(w, http.StatusOK, map[string]any{"updated": n})
}

func (s *Server) intelStatus(w http.ResponseWriter, r *http.Request) {
	st := s.intel.Statuses()
	writeJSON(w, http.StatusOK, map[string]any{"feeds": st})
}
