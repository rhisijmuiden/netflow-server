package api

import (
	"context"
	"net/http"
	"time"

	"github.com/rhisijmuiden/netflow-server/internal/store"
)

// audit records an action in the background; a slow database never slows
// the UI down.
func (s *Server) audit(r *http.Request, user, action, target, detail string, ok bool) {
	if user == "" {
		if sess, found := s.auth.Check(sessionToken(r)); found {
			user = sess.User
		}
	}
	e := store.AuditEntry{TS: time.Now().UTC(), User: user, Client: clientIP(r), Action: action, Target: target, Detail: detail, OK: ok}
	if s.st == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.st.InsertAudit(ctx, e); err != nil {
			s.log.Warn("audit: store", "err", err, "action", action)
		}
	}()
}

var auditActions = map[string]bool{"login": true, "login_failed": true, "logout": true, "password_changed": true,
	"alerts_handled": true, "alerts_reopened": true, "notify_saved": true, "notify_test": true,
	"unifi_saved": true, "unifi_test": true, "flows_exported": true, "retention_saved": true}

func (s *Server) auditLog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	action := q.Get("action")
	if action != "" && !auditActions[action] {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown action"})
		return
	}
	to := time.Now().UTC().Add(time.Minute)
	list, err := s.st.Audit(r.Context(), to.Add(-alertRange(q.Get("range"))), to, action, 1000)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}
