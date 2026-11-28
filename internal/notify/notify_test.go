package notify

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rhisijmuiden/netflow-server/internal/store"
)

var sample = []store.Alert{
	{ID: "1", TS: time.Now(), Kind: "threat", Severity: "critical", Title: "10.0.0.5 contacted 203.0.113.9, listed by Feodo"},
	{ID: "2", TS: time.Now(), Kind: "port_scan", Severity: "warning", Title: "10.0.0.7 probed 300 ports on 10.0.0.1"},
}

func TestValidate(t *testing.T) {
	s := Defaults()
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	s.Email.Enabled = true
	if s.Validate() == nil {
		t.Fatal("e-mail without SMTP server accepted")
	}
	s.SMTP.Host, s.SMTP.From, s.Email.To = "mail.example.com", "netflow@example.com", []string{"admin@example.com"}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	s.Email.To = []string{"not an address"}
	if s.Validate() == nil {
		t.Fatal("bad recipient accepted")
	}
	s.Email.To = []string{"a@example.com"}
	s.Webhook = Webhook{Enabled: true, URL: "ftp://x", Format: "json", MinSeverity: "info"}
	if s.Validate() == nil {
		t.Fatal("bad webhook URL accepted")
	}
}

func TestRender(t *testing.T) {
	set := Defaults()
	set.Language, set.BaseURL = "nl", "http://10.0.0.2:8080/"
	subj, text, htm := render(set, sample)
	if !strings.Contains(subj, "2 nieuwe") || !strings.Contains(text, "KRITIEK") || !strings.Contains(text, "http://10.0.0.2:8080/alerts") {
		t.Fatalf("subject %q text %q", subj, text)
	}
	if strings.Index(htm, "Feodo") > strings.Index(htm, "probed") {
		t.Fatal("critical alert must come first")
	}
	if subj, _, _ := render(set, sample[:1]); !strings.Contains(subj, "Feodo") {
		t.Fatalf("single alert subject %q", subj)
	}
}

func TestWebhookSigned(t *testing.T) {
	var got Payload
	var sig string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sig = r.Header.Get("X-Netflow-Signature")
		mac := hmac.New(sha256.New, []byte("s3cret"))
		mac.Write(body)
		if sig != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
			w.WriteHeader(401)
			return
		}
		_ = json.Unmarshal(body, &got)
	}))
	defer srv.Close()
	n := &Notifier{http: srv.Client()}
	set := Defaults()
	set.Webhook = Webhook{Enabled: true, URL: srv.URL, Format: "json", MinSeverity: "info", Secret: "s3cret"}
	if err := n.SendWebhook(context.Background(), set, sample); err != nil {
		t.Fatal(err)
	}
	if len(got.Alerts) != 2 || got.Source != "netflow-server" {
		t.Fatalf("payload %+v", got)
	}
	set.Webhook.Format = "slack"
	body, _ := webhookBody(set, sample)
	if !strings.Contains(string(body), `"text"`) || !strings.Contains(string(body), "🔴") {
		t.Fatalf("slack body %s", body)
	}
}

// fakeSMTP accepts one message without TLS or auth and returns its data.
func fakeSMTP(t *testing.T) (port int, data chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	data = make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		defer ln.Close()
		r := bufio.NewReader(c)
		say := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
		say("220 fake ESMTP")
		var msg strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				say("250-fake")
				say("250 8BITMIME")
			case cmd == "DATA":
				say("354 go ahead")
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if l == ".\r\n" {
						break
					}
					msg.WriteString(l)
				}
				data <- msg.String()
				say("250 ok")
			case cmd == "QUIT":
				say("221 bye")
				return
			default:
				say("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, data
}

func TestSendEmail(t *testing.T) {
	port, data := fakeSMTP(t)
	set := Defaults()
	set.SMTP = SMTP{Host: "127.0.0.1", Port: port, Security: "none", Auth: "none", From: "netflow@example.com", FromName: "Netflow"}
	set.Email = Email{Enabled: true, To: []string{"admin@example.com"}, MinSeverity: "warning"}
	if err := SendEmail(context.Background(), set, sample); err != nil {
		t.Fatal(err)
	}
	msg := <-data
	for _, want := range []string{"Subject: [Netflow] 2 new alert(s)", "To: <admin@example.com>", "text/html", "multipart/alternative"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message lacks %q:\n%s", want, msg)
		}
	}
}

func TestBatching(t *testing.T) {
	n, err := Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer srv.Close()
	set := Defaults()
	set.Webhook = Webhook{Enabled: true, URL: srv.URL, Format: "json", MinSeverity: "warning"}
	if err := n.Save(set); err != nil {
		t.Fatal(err)
	}
	n.Notify([]store.Alert{{Severity: "info", Title: "ignored"}})
	n.flush(context.Background(), "webhook")
	if calls != 0 {
		t.Fatal("info alert must be filtered")
	}
	n.Notify(sample)
	n.flush(context.Background(), "webhook")
	n.Notify(sample)
	n.flush(context.Background(), "webhook") // within the batch window
	if calls != 1 || !n.Statuses()["webhook"].OK {
		t.Fatalf("calls %d status %+v", calls, n.Statuses())
	}
}
