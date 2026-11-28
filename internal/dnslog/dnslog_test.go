package dnslog

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func freePort(t *testing.T) string {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().String()
}

func TestForwardAndLog(t *testing.T) {
	// Fake upstream: example.com has two addresses.
	up := freePort(t)
	srv := &dns.Server{Addr: up, Net: "udp", Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		if strings.EqualFold(r.Question[0].Name, "example.com.") {
			a1, _ := dns.NewRR("example.com. 60 IN A 93.184.216.34")
			a2, _ := dns.NewRR("example.com. 60 IN A 93.184.216.35")
			m.Answer = append(m.Answer, a1, a2)
		} else {
			m.Rcode = dns.RcodeNameError
		}
		_ = w.WriteMsg(m)
	})}
	go func() { _ = srv.ListenAndServe() }()
	defer srv.Shutdown()
	time.Sleep(100 * time.Millisecond)

	out := make(chan Entry, 10)
	l, err := Open(t.TempDir(), out, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	listen := freePort(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go l.Run(ctx)
	if err := l.Save(ctx, Settings{Enabled: true, Listen: listen, Upstreams: []string{up}}); err != nil {
		t.Fatal(err)
	}
	if !l.Status().Running {
		t.Fatalf("not running: %+v", l.Status())
	}

	c := &dns.Client{Timeout: 2 * time.Second}
	q := new(dns.Msg)
	q.SetQuestion("Example.COM.", dns.TypeA)
	r, _, err := c.Exchange(q, listen)
	if err != nil || len(r.Answer) != 2 {
		t.Fatalf("answer %v err %v", r, err)
	}
	e := <-out
	if e.Name != "example.com" || e.Type != "A" || len(e.Answers) != 2 || e.Rcode != "NOERROR" {
		t.Fatalf("entry %+v", e)
	}
	if n, ok := l.Name(netip.MustParseAddr("::ffff:93.184.216.35")); !ok || n != "example.com" {
		t.Fatalf("passive name %q", n)
	}
	q.SetQuestion("nope.invalid.", dns.TypeA)
	if r, _, _ := c.Exchange(q, listen); r == nil || r.Rcode != dns.RcodeNameError {
		t.Fatalf("NXDOMAIN not passed on: %v", r)
	}
	if l.Status().Queries != 2 {
		t.Fatalf("status %+v", l.Status())
	}
	if (Settings{Enabled: true, Listen: ":53", Upstreams: []string{"dns.example"}}).Validate() == nil {
		t.Fatal("hostname upstream accepted")
	}
}
