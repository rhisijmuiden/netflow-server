package api

import (
	"encoding/json"
	"errors"
	"mime"
	"net"
	"net/http"
	"strings"

	"github.com/rhisijmuiden/netflow-server/internal/auth"
)

const cookieName = "nfs_session"

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func sessionToken(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
}

// requireSession protects /api/* except health and the login endpoints. The
// web UI itself (static files) is public: it only shows the login page until
// the API accepts the session. A session that still has to change the first
// password can only reach /api/auth/*.
func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if !strings.HasPrefix(p, "/api/") || p == "/api/health" || p == "/api/auth/login" || !s.auth.Enabled() {
			next.ServeHTTP(w, r)
			return
		}
		sess, ok := s.auth.Check(sessionToken(r))
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "login required"})
			return
		}
		if sess.MustChange && !strings.HasPrefix(p, "/api/auth/") {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "password change required"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// decodeJSON only accepts application/json bodies, which a cross-site form
// cannot send; together with the SameSite cookie this blocks CSRF.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "expected application/json"})
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return false
	}
	return true
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	token, sess, err := s.auth.Login(clientIP(r), strings.TrimSpace(req.Username), req.Password)
	switch {
	case errors.Is(err, auth.ErrLocked):
		s.audit(r, req.Username, "login_failed", "", "locked", false)
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "locked"})
		return
	case errors.Is(err, auth.ErrInvalid):
		s.log.Warn("login failed", "client", clientIP(r), "user", req.Username)
		s.audit(r, req.Username, "login_failed", "", "", false)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid"})
		return
	case err != nil:
		s.fail(w, err)
		return
	}
	s.log.Info("login", "client", clientIP(r), "user", sess.User)
	s.audit(r, sess.User, "login", "", "", true)
	setSessionCookie(w, r, token, int(auth.SessionTTL.Seconds()))
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.audit(r, "", "logout", "", "", true)
	s.auth.Logout(sessionToken(r))
	setSessionCookie(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	if !s.auth.Enabled() {
		writeJSON(w, http.StatusOK, auth.Session{User: "admin"})
		return
	}
	sess, _ := s.auth.Check(sessionToken(r))
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	err := s.auth.ChangePassword(sessionToken(r), req.Current, req.New)
	switch {
	case errors.Is(err, auth.ErrTooShort):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "too_short", "min": auth.MinPasswordLen})
	case errors.Is(err, auth.ErrInvalid):
		s.audit(r, "", "password_changed", "", "wrong current password", false)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "wrong_current"})
	case err != nil:
		s.fail(w, err)
	default:
		s.log.Info("password changed", "client", clientIP(r))
		s.audit(r, "", "password_changed", "", "", true)
		w.WriteHeader(http.StatusNoContent)
	}
}
