// Package notify sends alerts by e-mail through your own SMTP server and to
// a webhook (generic JSON, Slack or Discord). Settings are edited in the UI
// and stored in <state_dir>/notify.json (mode 0600, it holds the SMTP
// password).
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	gomail "github.com/wneessen/go-mail"

	"github.com/rhisijmuiden/netflow-server/internal/store"
	"github.com/rhisijmuiden/netflow-server/internal/version"
)

// SMTP is the outgoing mail server.
type SMTP struct {
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Security   string `json:"security"` // starttls (587), tls (465, implicit), none (25)
	Auth       string `json:"auth"`     // auto, plain, login, cram-md5, none
	Username   string `json:"username"`
	Password   string `json:"password,omitempty"`
	From       string `json:"from"`
	FromName   string `json:"from_name"`
	SkipVerify bool   `json:"skip_verify"` // accept a self-signed certificate
}

// Email is who gets alert mails.
type Email struct {
	Enabled     bool     `json:"enabled"`
	To          []string `json:"to"`
	MinSeverity string   `json:"min_severity"`
}

// Webhook posts alerts to a URL.
type Webhook struct {
	Enabled     bool   `json:"enabled"`
	URL         string `json:"url"`
	Format      string `json:"format"` // json, slack, discord
	MinSeverity string `json:"min_severity"`
	Secret      string `json:"secret,omitempty"` // signs generic JSON with HMAC-SHA256
}

// Settings are all notification settings.
type Settings struct {
	SMTP     SMTP    `json:"smtp"`
	Email    Email   `json:"email"`
	Webhook  Webhook `json:"webhook"`
	Language string  `json:"language"` // en or nl, for the mails
	BaseURL  string  `json:"base_url"` // link to the web UI in messages
}

// Defaults for a new installation.
func Defaults() Settings {
	return Settings{
		SMTP:     SMTP{Port: 587, Security: "starttls", Auth: "auto", FromName: "Netflow Server"},
		Email:    Email{MinSeverity: "warning"},
		Webhook:  Webhook{Format: "json", MinSeverity: "warning"},
		Language: "en",
	}
}

// Validate checks the settings before they are saved or used.
func (s Settings) Validate() error {
	if s.SMTP.Host != "" {
		if s.SMTP.Port <= 0 || s.SMTP.Port > 65535 {
			return errors.New("smtp port must be 1-65535")
		}
		if !oneOf(s.SMTP.Security, "starttls", "tls", "none") {
			return errors.New("smtp security must be starttls, tls or none")
		}
		if !oneOf(s.SMTP.Auth, "auto", "plain", "login", "cram-md5", "none") {
			return errors.New("smtp auth must be auto, plain, login, cram-md5 or none")
		}
		if _, err := mail.ParseAddress(s.SMTP.From); err != nil {
			return fmt.Errorf("invalid sender address %q", s.SMTP.From)
		}
	}
	if s.Email.Enabled {
		if s.SMTP.Host == "" {
			return errors.New("configure the SMTP server before turning on alert e-mails")
		}
		if len(s.Email.To) == 0 {
			return errors.New("add at least one recipient")
		}
		for _, to := range s.Email.To {
			if _, err := mail.ParseAddress(to); err != nil {
				return fmt.Errorf("invalid recipient %q", to)
			}
		}
	}
	if s.Webhook.Enabled {
		if !strings.HasPrefix(s.Webhook.URL, "https://") && !strings.HasPrefix(s.Webhook.URL, "http://") {
			return errors.New("webhook URL must start with https:// or http://")
		}
		if !oneOf(s.Webhook.Format, "json", "slack", "discord") {
			return errors.New("webhook format must be json, slack or discord")
		}
	}
	for _, v := range []string{s.Email.MinSeverity, s.Webhook.MinSeverity} {
		if !oneOf(v, "info", "warning", "critical") {
			return errors.New("minimum severity must be info, warning or critical")
		}
	}
	if !oneOf(s.Language, "en", "nl") {
		return errors.New("language must be en or nl")
	}
	return nil
}

func oneOf(v string, opts ...string) bool {
	for _, o := range opts {
		if v == o {
			return true
		}
	}
	return false
}

// Notifier keeps the settings and sends batches of alerts.
type Notifier struct {
	path string
	log  *slog.Logger
	http *http.Client

	mu       sync.Mutex
	set      Settings
	pending  map[string][]store.Alert // channel -> alerts waiting
	lastSent map[string]time.Time
	status   map[string]Status
}

// Status is the result of the last delivery per channel.
type Status struct {
	At    time.Time `json:"at"`
	OK    bool      `json:"ok"`
	Error string    `json:"error,omitempty"`
	Count int       `json:"count"`
}

// Open loads <stateDir>/notify.json if it exists.
func Open(stateDir string, log *slog.Logger) (*Notifier, error) {
	n := &Notifier{
		path: filepath.Join(stateDir, "notify.json"), log: log,
		http: &http.Client{Timeout: 15 * time.Second},
		set:  Defaults(), pending: map[string][]store.Alert{}, lastSent: map[string]time.Time{}, status: map[string]Status{},
	}
	data, err := os.ReadFile(n.path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &n.set); err != nil {
			return nil, fmt.Errorf("parse %s: %w", n.path, err)
		}
	case !os.IsNotExist(err):
		return nil, err
	}
	return n, nil
}

// Settings returns a copy of the current settings.
func (n *Notifier) Settings() Settings {
	n.mu.Lock()
	defer n.mu.Unlock()
	s := n.set
	s.Email.To = append([]string(nil), s.Email.To...)
	return s
}

// Statuses returns the last delivery result per channel (email, webhook).
func (n *Notifier) Statuses() map[string]Status {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make(map[string]Status, len(n.status))
	for k, v := range n.status {
		out[k] = v
	}
	return out
}

// Save validates and stores new settings.
func (n *Notifier) Save(s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(n.path), 0o700); err != nil {
		return err
	}
	tmp := n.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, n.path); err != nil {
		return err
	}
	n.mu.Lock()
	n.set = s
	n.mu.Unlock()
	return nil
}

// Notify queues new alerts; Run sends them.
func (n *Notifier) Notify(alerts []store.Alert) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, a := range alerts {
		if n.set.Email.Enabled && store.SeverityAtLeast(a.Severity, n.set.Email.MinSeverity) {
			n.pending["email"] = append(n.pending["email"], a)
		}
		if n.set.Webhook.Enabled && store.SeverityAtLeast(a.Severity, n.set.Webhook.MinSeverity) {
			n.pending["webhook"] = append(n.pending["webhook"], a)
		}
	}
	for ch, list := range n.pending {
		if len(list) > 500 { // keep the newest when a channel is down
			n.pending[ch] = list[len(list)-500:]
		}
	}
}

// Batching: at most one message per channel every few minutes, so a burst
// of alerts becomes one mail. Critical alerts go out within a minute.
const (
	batchEvery    = 5 * time.Minute
	criticalEvery = time.Minute
)

// Run sends queued alerts until ctx ends.
func (n *Notifier) Run(ctx context.Context) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, ch := range []string{"email", "webhook"} {
			n.flush(ctx, ch)
		}
	}
}

func (n *Notifier) flush(ctx context.Context, ch string) {
	n.mu.Lock()
	list := n.pending[ch]
	wait := batchEvery
	for _, a := range list {
		if a.Severity == "critical" {
			wait = criticalEvery
		}
	}
	if len(list) == 0 || time.Since(n.lastSent[ch]) < wait {
		n.mu.Unlock()
		return
	}
	n.pending[ch] = nil
	n.lastSent[ch] = time.Now()
	set := n.set
	n.mu.Unlock()

	var err error
	if ch == "email" {
		err = SendEmail(ctx, set, list)
	} else {
		err = n.SendWebhook(ctx, set, list)
	}
	st := Status{At: time.Now().UTC(), OK: err == nil, Count: len(list)}
	if err != nil {
		st.Error = err.Error()
		n.log.Warn("notify: "+ch+" failed", "err", err, "alerts", len(list))
	} else {
		n.log.Info("notify: sent", "channel", ch, "alerts", len(list))
	}
	n.mu.Lock()
	n.status[ch] = st
	n.mu.Unlock()
}

// ---- e-mail ----

// SendEmail sends one message with all alerts through the SMTP server.
func SendEmail(ctx context.Context, set Settings, alerts []store.Alert) error {
	if set.SMTP.Host == "" {
		return errors.New("no SMTP server configured")
	}
	if len(set.Email.To) == 0 {
		return errors.New("no recipients")
	}
	m := gomail.NewMsg()
	if set.SMTP.FromName != "" {
		if err := m.FromFormat(set.SMTP.FromName, set.SMTP.From); err != nil {
			return err
		}
	} else if err := m.From(set.SMTP.From); err != nil {
		return err
	}
	if err := m.To(set.Email.To...); err != nil {
		return err
	}
	m.SetMessageID()
	m.SetDate()
	m.SetUserAgent("Netflow Server " + version.Version)
	subject, text, htm := render(set, alerts)
	m.Subject(subject)
	m.SetBodyString(gomail.TypeTextPlain, text)
	m.AddAlternativeString(gomail.TypeTextHTML, htm)

	c, err := client(set.SMTP)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return c.DialAndSendWithContext(ctx, m)
}

func client(s SMTP) (*gomail.Client, error) {
	opts := []gomail.Option{
		gomail.WithPort(s.Port),
		gomail.WithTimeout(20 * time.Second),
		gomail.WithTLSConfig(&tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: s.SkipVerify}), //nolint:gosec // the admin chose it for a self-signed server
	}
	switch s.Security {
	case "tls":
		opts = append(opts, gomail.WithSSL())
	case "none":
		opts = append(opts, gomail.WithTLSPolicy(gomail.NoTLS))
	default:
		opts = append(opts, gomail.WithTLSPolicy(gomail.TLSMandatory))
	}
	if s.Auth != "none" && s.Username != "" {
		switch s.Auth {
		case "plain":
			opts = append(opts, gomail.WithSMTPAuth(gomail.SMTPAuthPlain))
		case "login":
			opts = append(opts, gomail.WithSMTPAuth(gomail.SMTPAuthLogin))
		case "cram-md5":
			opts = append(opts, gomail.WithSMTPAuth(gomail.SMTPAuthCramMD5))
		default:
			opts = append(opts, gomail.WithSMTPAuth(gomail.SMTPAuthAutoDiscover))
		}
		opts = append(opts, gomail.WithUsername(s.Username), gomail.WithPassword(s.Password))
	}
	return gomail.NewClient(s.Host, opts...)
}

var words = map[string]map[string]string{
	"en": {
		"subject": "[Netflow] %d new alert(s)", "subjectOne": "[Netflow] %s", "intro": "Netflow Server found %d new alert(s).",
		"open": "Open the alerts", "test": "Test message from Netflow Server", "testBody": "This is a test. If you can read this, alert e-mails work.",
		"critical": "Critical", "warning": "Warning", "info": "Info", "footer": "Sent by Netflow Server %s. Change these mails under Mail server (SMTP).",
	},
	"nl": {
		"subject": "[Netflow] %d nieuwe alert(s)", "subjectOne": "[Netflow] %s", "intro": "Netflow Server heeft %d nieuwe alert(s) gevonden.",
		"open": "Alerts openen", "test": "Testbericht van Netflow Server", "testBody": "Dit is een test. Kun je dit lezen, dan werken de alert-mails.",
		"critical": "Kritiek", "warning": "Waarschuwing", "info": "Info", "footer": "Verstuurd door Netflow Server %s. Deze mails pas je aan onder Mailserver (SMTP).",
	},
}

var sevColor = map[string]string{"critical": "#DC2626", "warning": "#D97706", "info": "#0D9488"}

func render(set Settings, alerts []store.Alert) (subject, text, htm string) {
	w := words[set.Language]
	if w == nil {
		w = words["en"]
	}
	if len(alerts) == 0 { // test message
		return w["test"], w["testBody"] + "\n", "<p>" + html.EscapeString(w["testBody"]) + "</p>"
	}
	sorted := append([]store.Alert(nil), alerts...)
	sort.SliceStable(sorted, func(i, j int) bool { return rank(sorted[i].Severity) > rank(sorted[j].Severity) })
	if len(sorted) == 1 {
		subject = fmt.Sprintf(w["subjectOne"], sorted[0].Title)
	} else {
		subject = fmt.Sprintf(w["subject"], len(sorted))
	}
	link := strings.TrimRight(set.BaseURL, "/") + "/alerts"

	var tb, hb strings.Builder
	fmt.Fprintf(&tb, w["intro"]+"\n\n", len(sorted))
	hb.WriteString(`<div style="font-family:system-ui,-apple-system,Segoe UI,sans-serif;color:#0F172A;max-width:680px">`)
	fmt.Fprintf(&hb, `<p style="font-size:15px">%s</p><table style="border-collapse:collapse;width:100%%;font-size:14px">`, html.EscapeString(fmt.Sprintf(w["intro"], len(sorted))))
	for _, a := range sorted {
		ts := a.TS.Local().Format("2006-01-02 15:04")
		fmt.Fprintf(&tb, "[%s] %s  %s\n", strings.ToUpper(w[a.Severity]), ts, a.Title)
		fmt.Fprintf(&hb, `<tr><td style="padding:8px 10px 8px 0;border-bottom:1px solid #E2E8F0;white-space:nowrap;vertical-align:top">`+
			`<span style="display:inline-block;padding:2px 8px;border-radius:999px;font-size:11px;font-weight:600;color:#fff;background:%s">%s</span></td>`+
			`<td style="padding:8px 0;border-bottom:1px solid #E2E8F0"><div>%s</div><div style="color:#64748B;font-size:12px">%s</div></td></tr>`,
			sevColor[a.Severity], html.EscapeString(w[a.Severity]), html.EscapeString(a.Title), html.EscapeString(ts))
	}
	hb.WriteString(`</table>`)
	if set.BaseURL != "" {
		fmt.Fprintf(&tb, "\n%s: %s\n", w["open"], link)
		fmt.Fprintf(&hb, `<p style="margin:20px 0"><a href="%s" style="display:inline-block;padding:10px 16px;border-radius:8px;background:#0D9488;color:#fff;text-decoration:none;font-weight:600">%s</a></p>`,
			html.EscapeString(link), html.EscapeString(w["open"]))
	}
	footer := fmt.Sprintf(w["footer"], version.Version)
	fmt.Fprintf(&tb, "\n-- \n%s\n", footer)
	fmt.Fprintf(&hb, `<p style="color:#94A3B8;font-size:12px">%s</p></div>`, html.EscapeString(footer))
	return subject, tb.String(), hb.String()
}

func rank(sev string) int {
	switch sev {
	case "critical":
		return 2
	case "warning":
		return 1
	}
	return 0
}

// ---- webhook ----

// Payload is the generic JSON webhook body.
type Payload struct {
	Source  string        `json:"source"`
	Version string        `json:"version"`
	URL     string        `json:"url,omitempty"`
	Test    bool          `json:"test,omitempty"`
	Alerts  []store.Alert `json:"alerts"`
}

// SendWebhook posts the alerts in the configured format.
func (n *Notifier) SendWebhook(ctx context.Context, set Settings, alerts []store.Alert) error {
	body, err := webhookBody(set, alerts)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, set.Webhook.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "netflow-server/"+version.Version)
	if set.Webhook.Format == "json" && set.Webhook.Secret != "" {
		mac := hmac.New(sha256.New, []byte(set.Webhook.Secret))
		mac.Write(body)
		req.Header.Set("X-Netflow-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	res, err := n.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("webhook answered %s", res.Status)
	}
	return nil
}

func webhookBody(set Settings, alerts []store.Alert) ([]byte, error) {
	link := ""
	if set.BaseURL != "" {
		link = strings.TrimRight(set.BaseURL, "/") + "/alerts"
	}
	if set.Webhook.Format == "json" {
		p := Payload{Source: "netflow-server", Version: version.Version, URL: link, Test: len(alerts) == 0, Alerts: alerts}
		if p.Alerts == nil {
			p.Alerts = []store.Alert{}
		}
		return json.Marshal(p)
	}
	subject, text, _ := render(set, alerts)
	if len(alerts) > 0 {
		var b strings.Builder
		for i, a := range alerts {
			if i == 20 {
				fmt.Fprintf(&b, "… +%d\n", len(alerts)-20)
				break
			}
			icon := map[string]string{"critical": "🔴", "warning": "🟠", "info": "🔵"}[a.Severity]
			fmt.Fprintf(&b, "%s %s\n", icon, a.Title)
		}
		if link != "" {
			fmt.Fprintf(&b, "%s\n", link)
		}
		text = b.String()
	}
	msg := "*" + subject + "*\n" + text
	if set.Webhook.Format == "discord" {
		msg = "**" + subject + "**\n" + text
		if len(msg) > 1990 {
			msg = msg[:1990] + "…"
		}
		return json.Marshal(map[string]string{"content": msg})
	}
	return json.Marshal(map[string]string{"text": msg})
}
