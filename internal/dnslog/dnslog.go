// Package dnslog is an optional DNS forwarder that records which device
// looked up which domain. Flows only carry IP addresses; with the DNS log
// the UI can show "youtube.com" for an address and list the domains a
// device used.
//
// Point the DHCP DNS server of a network (in UniFi: Settings > Networks >
// DHCP > DNS Server) at this machine, or one device for a test. Queries are
// passed on unchanged to the upstream servers (by default your gateway, so
// UniFi's own filtering keeps working).
package dnslog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/miekg/dns"
)

// Settings are stored in <state_dir>/dnslog.json.
type Settings struct {
	Enabled   bool     `json:"enabled"`
	Listen    string   `json:"listen"`    // :53
	Upstreams []string `json:"upstreams"` // 10.10.4.254, 1.1.1.1:53
}

// Validate checks settings before saving.
func (s Settings) Validate() error {
	if !s.Enabled {
		return nil
	}
	if _, _, err := net.SplitHostPort(s.Listen); err != nil {
		return fmt.Errorf("listen address %q: use host:port, for example :53", s.Listen)
	}
	if len(s.Upstreams) == 0 {
		return errors.New("add at least one upstream DNS server")
	}
	for _, u := range s.Upstreams {
		if _, err := netip.ParseAddrPort(upstream(u)); err != nil {
			return fmt.Errorf("upstream %q is not an IP address", u)
		}
	}
	return nil
}

func upstream(u string) string {
	u = strings.TrimSpace(u)
	if _, err := netip.ParseAddr(u); err == nil {
		return net.JoinHostPort(u, "53")
	}
	return u
}

// Entry is one answered query.
type Entry struct {
	TS      time.Time
	Client  netip.Addr
	Name    string // without the trailing dot, lower case
	Type    string // A, AAAA, HTTPS, ...
	Rcode   string // NOERROR, NXDOMAIN, ...
	Answers []netip.Addr
}

// Status is shown in the UI.
type Status struct {
	Running bool      `json:"running"`
	Error   string    `json:"error,omitempty"`
	Since   time.Time `json:"since,omitempty"`
	Queries uint64    `json:"queries"`
	Failed  uint64    `json:"failed"`
	Clients int       `json:"clients"`
}

// Logger runs the forwarder and keeps a passive-DNS map of address to name.
type Logger struct {
	path string
	log  *slog.Logger
	out  chan<- Entry

	mu      sync.RWMutex
	set     Settings
	names   map[netip.Addr]nameAt // answer address -> last name that resolved to it
	clients map[netip.Addr]struct{}
	status  Status
	stop    func()

	queries, failed atomic.Uint64
}

type nameAt struct {
	name string
	at   time.Time
}

// Open loads the settings; entries are sent to out for storage.
func Open(stateDir string, out chan<- Entry, log *slog.Logger) (*Logger, error) {
	l := &Logger{path: filepath.Join(stateDir, "dnslog.json"), log: log, out: out,
		set:   Settings{Listen: ":53"},
		names: map[netip.Addr]nameAt{}, clients: map[netip.Addr]struct{}{}}
	data, err := os.ReadFile(l.path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &l.set); err != nil {
			return nil, fmt.Errorf("parse %s: %w", l.path, err)
		}
	case !os.IsNotExist(err):
		return nil, err
	}
	return l, nil
}

// Settings returns the current settings.
func (l *Logger) Settings() Settings {
	if l == nil {
		return Settings{}
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	s := l.set
	s.Upstreams = append([]string(nil), s.Upstreams...)
	return s
}

// Status reports whether the forwarder runs.
func (l *Logger) Status() Status {
	if l == nil {
		return Status{}
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	st := l.status
	st.Queries, st.Failed, st.Clients = l.queries.Load(), l.failed.Load(), len(l.clients)
	return st
}

// Name returns the domain an address was last looked up as.
func (l *Logger) Name(a netip.Addr) (string, bool) {
	if l == nil {
		return "", false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	n, ok := l.names[a.Unmap()]
	return n.name, ok
}

// Learn adds known names (from the database at start-up).
func (l *Logger) Learn(m map[netip.Addr]string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for a, n := range m {
		if _, ok := l.names[a]; !ok {
			l.names[a] = nameAt{n, time.Time{}}
		}
	}
}

// Save stores the settings and restarts the forwarder.
func (l *Logger) Save(ctx context.Context, s Settings) error {
	for i, u := range s.Upstreams {
		s.Upstreams[i] = strings.TrimSpace(u)
	}
	if s.Listen == "" {
		s.Listen = ":53"
	}
	if err := s.Validate(); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, l.path); err != nil {
		return err
	}
	l.mu.Lock()
	l.set = s
	l.mu.Unlock()
	return l.restart(ctx)
}

// Run starts the forwarder when enabled and stops it with ctx.
func (l *Logger) Run(ctx context.Context) {
	if err := l.restart(ctx); err != nil {
		l.log.Warn("dnslog: start", "err", err)
	}
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			l.mu.Lock()
			if l.stop != nil {
				l.stop()
			}
			l.mu.Unlock()
			return
		case <-t.C:
			l.prune()
		}
	}
}

// prune keeps the passive-DNS map bounded.
func (l *Logger) prune() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.names) < 500000 {
		return
	}
	cut := time.Now().Add(-24 * time.Hour)
	for a, n := range l.names {
		if n.at.Before(cut) {
			delete(l.names, a)
		}
	}
}

func (l *Logger) restart(ctx context.Context) error {
	l.mu.Lock()
	if l.stop != nil {
		l.stop()
		l.stop = nil
	}
	s := l.set
	l.status = Status{}
	l.mu.Unlock()
	if !s.Enabled {
		return nil
	}

	h := dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) { l.handle(w, r, s.Upstreams) })
	stop, err := serve(s.Listen, h)
	if err != nil && isWildcard(s.Listen) && errors.Is(err, syscall.EADDRINUSE) {
		// systemd-resolved holds 127.0.0.53:53 on most Debian systems, which
		// blocks a wildcard bind; listen on every other address instead.
		var addrs []string
		addrs, err = localAddrs(s.Listen)
		if err == nil {
			stop, err = serveAll(addrs, h)
		}
	}
	if err != nil {
		msg := fmt.Sprintf("cannot listen on %s: %v", s.Listen, err)
		l.mu.Lock()
		l.status = Status{Error: msg}
		l.mu.Unlock()
		return errors.New(msg)
	}
	l.mu.Lock()
	l.status = Status{Running: true, Since: time.Now().UTC()}
	l.stop = stop
	l.mu.Unlock()
	l.log.Info("dnslog: forwarding DNS", "listen", s.Listen, "upstreams", s.Upstreams)
	return nil
}

func isWildcard(listen string) bool {
	host, _, _ := net.SplitHostPort(listen)
	return host == "" || host == "0.0.0.0" || host == "::"
}

// localAddrs lists host:port for every non-loopback, non-link-local address.
func localAddrs(listen string) ([]string, error) {
	_, port, _ := net.SplitHostPort(listen)
	ifas, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, ia := range ifas {
		pfx, err := netip.ParsePrefix(ia.String())
		if err != nil {
			continue
		}
		a := pfx.Addr()
		if a.IsLoopback() || a.IsLinkLocalUnicast() {
			continue
		}
		out = append(out, net.JoinHostPort(a.String(), port))
	}
	if len(out) == 0 {
		return nil, errors.New("no network address to listen on")
	}
	return out, nil
}

func serveAll(addrs []string, h dns.Handler) (func(), error) {
	var stops []func()
	all := func() {
		for _, f := range stops {
			f()
		}
	}
	for _, a := range addrs {
		stop, err := serve(a, h)
		if err != nil {
			all()
			return nil, err
		}
		stops = append(stops, stop)
	}
	return all, nil
}

// serve starts a UDP and a TCP server on addr.
func serve(addr string, h dns.Handler) (func(), error) {
	udp := &dns.Server{Addr: addr, Net: "udp", Handler: h}
	tcp := &dns.Server{Addr: addr, Net: "tcp", Handler: h}
	errc := make(chan error, 2)
	started := make(chan struct{}, 2)
	udp.NotifyStartedFunc = func() { started <- struct{}{} }
	tcp.NotifyStartedFunc = func() { started <- struct{}{} }
	go func() { errc <- udp.ListenAndServe() }()
	go func() { errc <- tcp.ListenAndServe() }()
	stop := func() { _ = udp.Shutdown(); _ = tcp.Shutdown() }
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case err := <-errc:
			stop()
			return nil, err
		case <-time.After(5 * time.Second):
			stop()
			return nil, fmt.Errorf("listen on %s timed out", addr)
		}
	}
	return stop, nil
}

func (l *Logger) handle(w dns.ResponseWriter, r *dns.Msg, ups []string) {
	l.queries.Add(1)
	var resp *dns.Msg
	var err error
	for _, u := range ups {
		c := &dns.Client{Net: "udp", Timeout: 3 * time.Second}
		if _, isTCP := w.RemoteAddr().(*net.TCPAddr); isTCP {
			c.Net = "tcp"
		}
		resp, _, err = c.Exchange(r, upstream(u))
		if err == nil && resp != nil && resp.Truncated && c.Net == "udp" {
			c.Net = "tcp"
			resp, _, err = c.Exchange(r, upstream(u))
		}
		if err == nil && resp != nil {
			break
		}
	}
	if err != nil || resp == nil {
		l.failed.Add(1)
		m := new(dns.Msg)
		m.SetRcode(r, dns.RcodeServerFailure)
		_ = w.WriteMsg(m)
		return
	}
	_ = w.WriteMsg(resp)
	l.record(w.RemoteAddr(), r, resp)
}

func (l *Logger) record(remote net.Addr, q, resp *dns.Msg) {
	if len(q.Question) == 0 {
		return
	}
	var client netip.Addr
	switch a := remote.(type) {
	case *net.UDPAddr:
		client, _ = netip.AddrFromSlice(a.IP)
	case *net.TCPAddr:
		client, _ = netip.AddrFromSlice(a.IP)
	}
	e := Entry{
		TS: time.Now().UTC(), Client: client.Unmap(),
		Name:  strings.ToLower(strings.TrimSuffix(q.Question[0].Name, ".")),
		Type:  dns.TypeToString[q.Question[0].Qtype],
		Rcode: dns.RcodeToString[resp.Rcode],
	}
	for _, rr := range resp.Answer {
		switch v := rr.(type) {
		case *dns.A:
			if a, ok := netip.AddrFromSlice(v.A); ok {
				e.Answers = append(e.Answers, a.Unmap())
			}
		case *dns.AAAA:
			if a, ok := netip.AddrFromSlice(v.AAAA); ok {
				e.Answers = append(e.Answers, a)
			}
		}
	}
	l.mu.Lock()
	l.clients[e.Client] = struct{}{}
	for _, a := range e.Answers {
		l.names[a] = nameAt{e.Name, e.TS}
	}
	l.mu.Unlock()
	select {
	case l.out <- e:
	default: // storage is behind; the answer was already sent
	}
}
