package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/rhisijmuiden/netflow-server/internal/auth"
	"github.com/rhisijmuiden/netflow-server/internal/config"
)

func TestLoginFlow(t *testing.T) {
	cfg := config.Default()
	am, err := auth.New(t.TempDir(), "admin", "first-password")
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}}
	srv := httptest.NewServer(New(cfg, Deps{Auth: am, UI: ui}, slog.New(slog.NewTextHandler(io.Discard, nil))))
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}

	status := func(method, path, body string) int {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.Header.Get("WWW-Authenticate") != "" {
			t.Fatal("must not trigger the browser's basic-auth popup")
		}
		return res.StatusCode
	}

	if s := status("GET", "/", ""); s != 200 {
		t.Fatalf("UI should load without a session, got %d", s)
	}
	if s := status("GET", "/api/info", ""); s != 401 {
		t.Fatalf("API without session: %d", s)
	}
	if s := status("POST", "/api/auth/login", `{"username":"admin","password":"wrong"}`); s != 401 {
		t.Fatalf("wrong password: %d", s)
	}
	// A cross-site form post cannot send JSON.
	req, _ := http.NewRequest("POST", srv.URL+"/api/auth/login", strings.NewReader("username=admin&password=first-password"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if res, _ := c.Do(req); res.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("form post: %d", res.StatusCode)
	}
	if s := status("POST", "/api/auth/login", `{"username":"admin","password":"first-password"}`); s != 200 {
		t.Fatalf("login: %d", s)
	}
	if s := status("GET", "/api/info", ""); s != 403 {
		t.Fatalf("data must be blocked until the first password is changed, got %d", s)
	}
	if s := status("POST", "/api/auth/password", `{"current":"first-password","new":"my-own-password"}`); s != 204 {
		t.Fatalf("change password: %d", s)
	}
	if s := status("GET", "/api/auth/me", ""); s != 200 {
		t.Fatalf("me: %d", s)
	}
	if s := status("POST", "/api/auth/logout", "{}"); s != 204 {
		t.Fatalf("logout: %d", s)
	}
	if s := status("GET", "/api/auth/me", ""); s != 401 {
		t.Fatalf("after logout: %d", s)
	}
}
