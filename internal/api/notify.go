package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/rhisijmuiden/netflow-server/internal/notify"
	"github.com/rhisijmuiden/netflow-server/internal/store"
)

// notifyView is the settings as the UI sees them: secrets are never sent
// back, only whether they are set.
type notifyView struct {
	notify.Settings
	HasPassword bool                     `json:"has_password"`
	HasSecret   bool                     `json:"has_secret"`
	Status      map[string]notify.Status `json:"status"`
}

func (s *Server) notifySettings(w http.ResponseWriter, r *http.Request) {
	if s.notify == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "notifications unavailable"})
		return
	}
	set := s.notify.Settings()
	v := notifyView{Settings: set, HasPassword: set.SMTP.Password != "", HasSecret: set.Webhook.Secret != "", Status: s.notify.Statuses()}
	v.SMTP.Password, v.Webhook.Secret = "", ""
	writeJSON(w, http.StatusOK, v)
}

type notifyRequest struct {
	notify.Settings
	// An empty password or secret keeps the stored one; these clear it.
	ClearPassword bool   `json:"clear_password"`
	ClearSecret   bool   `json:"clear_secret"`
	Channel       string `json:"channel"` // for test: email or webhook
}

// merge applies the request to the stored settings, keeping secrets.
func (s *Server) merge(req notifyRequest) notify.Settings {
	cur := s.notify.Settings()
	next := req.Settings
	if next.SMTP.Password == "" && !req.ClearPassword {
		next.SMTP.Password = cur.SMTP.Password
	}
	if next.Webhook.Secret == "" && !req.ClearSecret {
		next.Webhook.Secret = cur.Webhook.Secret
	}
	return next
}

func (s *Server) saveNotify(w http.ResponseWriter, r *http.Request) {
	var req notifyRequest
	if s.notify == nil || !decodeJSON(w, r, &req) {
		return
	}
	if err := s.notify.Save(s.merge(req)); err != nil {
		s.audit(r, "", "notify_saved", "", err.Error(), false)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.log.Info("notification settings saved")
	s.audit(r, "", "notify_saved", "", fmt.Sprintf("email %v, webhook %v", req.Email.Enabled, req.Webhook.Enabled), true)
	s.notifySettings(w, r)
}

// testNotify sends a test message with the settings from the form, which
// do not have to be saved yet.
func (s *Server) testNotify(w http.ResponseWriter, r *http.Request) {
	var req notifyRequest
	if s.notify == nil || !decodeJSON(w, r, &req) {
		return
	}
	set := s.merge(req)
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	var err error
	switch req.Channel {
	case "email":
		set.Email.Enabled = true
		if err = set.Validate(); err == nil {
			err = notify.SendEmail(ctx, set, nil)
		}
	case "webhook":
		set.Webhook.Enabled = true
		if err = set.Validate(); err == nil {
			err = s.notify.SendWebhook(ctx, set, []store.Alert{})
		}
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "channel must be email or webhook"})
		return
	}
	if err != nil {
		s.audit(r, "", "notify_test", req.Channel, err.Error(), false)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	s.audit(r, "", "notify_test", req.Channel, "", true)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
