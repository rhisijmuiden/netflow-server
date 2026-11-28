// Package intel keeps lists of known malicious IP addresses (threat-intel
// feeds) up to date and answers whether an address is on one of them.
package intel

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go4.org/netipx"
)

// Feed is one public blocklist.
type Feed struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Severity string `json:"severity"` // severity of a connection from your network to a listed address
	About    string `json:"about"`
	parse    func(io.Reader) ([]netip.Prefix, error)
}

// Feeds are free, widely used and low on false positives.
var Feeds = []Feed{
	{ID: "feodo", Name: "abuse.ch Feodo Tracker", URL: "https://feodotracker.abuse.ch/downloads/ipblocklist.txt",
		Severity: "critical", About: "Botnet command-and-control servers (Emotet, QakBot, ...)", parse: parseLines},
	{ID: "threatfox", Name: "abuse.ch ThreatFox", URL: "https://threatfox.abuse.ch/export/csv/ip-port/recent/",
		Severity: "critical", About: "Malware infrastructure reported in the last days", parse: parseThreatFox},
	{ID: "spamhaus-drop", Name: "Spamhaus DROP (IPv4)", URL: "https://www.spamhaus.org/drop/drop_v4.json",
		Severity: "warning", About: "Hijacked and criminal netblocks", parse: parseSpamhaus},
	{ID: "spamhaus-drop6", Name: "Spamhaus DROP (IPv6)", URL: "https://www.spamhaus.org/drop/drop_v6.json",
		Severity: "warning", About: "Hijacked and criminal netblocks", parse: parseSpamhaus},
	{ID: "et-compromised", Name: "Emerging Threats compromised IPs", URL: "https://rules.emergingthreats.net/blockrules/compromised-ips.txt",
		Severity: "warning", About: "Hosts known to be compromised", parse: parseLines},
}

// Status is shown in the UI.
type Status struct {
	Feed
	Entries int       `json:"entries"`
	Updated time.Time `json:"updated,omitempty"`
	Error   string    `json:"error,omitempty"`
}

// Match says which feeds list an address.
type Match struct {
	FeedID   string
	FeedName string
	Severity string
}

type list struct {
	set     *netipx.IPSet
	entries int
	updated time.Time
	err     string
}

// DB holds the loaded lists.
type DB struct {
	dir   string
	log   *slog.Logger
	mu    sync.RWMutex
	lists map[string]*list
}

const refresh = 6 * time.Hour

// Open loads the lists that were downloaded before.
func Open(dir string, log *slog.Logger) *DB {
	d := &DB{dir: dir, log: log, lists: map[string]*list{}}
	for _, f := range Feeds {
		if l, err := d.load(f); err == nil {
			d.lists[f.ID] = l
		}
	}
	return d
}

// Lookup returns every feed that lists a.
func (d *DB) Lookup(a netip.Addr) []Match {
	if d == nil {
		return nil
	}
	a = a.Unmap()
	d.mu.RLock()
	defer d.mu.RUnlock()
	var out []Match
	for _, f := range Feeds {
		if l := d.lists[f.ID]; l != nil && l.set.Contains(a) {
			out = append(out, Match{FeedID: f.ID, FeedName: f.Name, Severity: f.Severity})
		}
	}
	return out
}

// Statuses lists the feeds with their size and last update.
func (d *DB) Statuses() []Status {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]Status, 0, len(Feeds))
	for _, f := range Feeds {
		st := Status{Feed: f}
		if l := d.lists[f.ID]; l != nil {
			st.Entries, st.Updated, st.Error = l.entries, l.updated, l.err
		}
		out = append(out, st)
	}
	return out
}

// Keep refreshes the feeds now and every few hours.
func (d *DB) Keep(ctx context.Context) {
	t := time.NewTicker(30 * time.Minute)
	defer t.Stop()
	for {
		d.Update(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Update downloads feeds whose copy is older than the refresh interval.
func (d *DB) Update(ctx context.Context) {
	if err := os.MkdirAll(d.dir, 0o755); err != nil {
		d.log.Warn("intel: state dir", "err", err)
		return
	}
	for _, f := range Feeds {
		path := filepath.Join(d.dir, f.ID+".txt")
		if st, err := os.Stat(path); err == nil && time.Since(st.ModTime()) < refresh {
			continue
		}
		err := fetch(ctx, f.URL, path)
		if err == nil {
			var l *list
			if l, err = d.load(f); err == nil {
				d.mu.Lock()
				d.lists[f.ID] = l
				d.mu.Unlock()
				d.log.Info("intel: feed updated", "feed", f.ID, "entries", l.entries)
				continue
			}
		}
		d.log.Warn("intel: feed update failed", "feed", f.ID, "err", err)
		d.mu.Lock()
		if l := d.lists[f.ID]; l != nil {
			l.err = err.Error()
		} else {
			d.lists[f.ID] = &list{set: &netipx.IPSet{}, err: err.Error()}
		}
		d.mu.Unlock()
	}
}

func (d *DB) load(f Feed) (*list, error) {
	path := filepath.Join(d.dir, f.ID+".txt")
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	st, _ := fh.Stat()
	prefixes, err := f.parse(fh)
	if err != nil {
		return nil, err
	}
	var b netipx.IPSetBuilder
	n := 0
	for _, p := range prefixes {
		if p.Bits() < 8 || isLocal(p.Addr()) {
			continue // never flag private, reserved or absurdly large ranges
		}
		b.AddPrefix(p.Masked())
		n++
	}
	set, err := b.IPSet()
	if err != nil {
		return nil, err
	}
	return &list{set: set, entries: n, updated: st.ModTime()}, nil
}

func isLocal(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsMulticast() || a.IsUnspecified() ||
		(a.Is4() && netip.MustParsePrefix("100.64.0.0/10").Contains(a))
}

func fetch(ctx context.Context, url, dest string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "netflow-server")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, res.Status)
	}
	tmp := dest + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(res.Body, 64<<20)); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

// parseAddr accepts an address or a prefix.
func parseAddr(s string) (netip.Prefix, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return netip.Prefix{}, false
	}
	if p, err := netip.ParsePrefix(s); err == nil {
		return p, true
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return netip.PrefixFrom(a, a.BitLen()), true
	}
	return netip.Prefix{}, false
}

// parseLines reads one address or prefix per line; # and ; start comments.
func parseLines(r io.Reader) ([]netip.Prefix, error) {
	var out []netip.Prefix
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexAny(line, "#;"); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if p, ok := parseAddr(fields[0]); ok {
			out = append(out, p)
		}
	}
	return out, sc.Err()
}

// parseThreatFox reads the ThreatFox CSV: the 3rd column is "ip:port".
func parseThreatFox(r io.Reader) ([]netip.Prefix, error) {
	var out []netip.Prefix
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.Split(line, ",")
		if len(cols) < 3 {
			continue
		}
		v := strings.Trim(strings.TrimSpace(cols[2]), `"`)
		if ap, err := netip.ParseAddrPort(v); err == nil {
			out = append(out, netip.PrefixFrom(ap.Addr(), ap.Addr().BitLen()))
		} else if p, ok := parseAddr(v); ok {
			out = append(out, p)
		}
	}
	return out, sc.Err()
}

// parseSpamhaus reads Spamhaus' NDJSON: {"cidr":"1.2.3.0/24",...} per line.
func parseSpamhaus(r io.Reader) ([]netip.Prefix, error) {
	var out []netip.Prefix
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		var rec struct {
			CIDR string `json:"cidr"`
		}
		if json.Unmarshal(sc.Bytes(), &rec) != nil || rec.CIDR == "" {
			continue
		}
		if p, ok := parseAddr(rec.CIDR); ok {
			out = append(out, p)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("no entries")
	}
	return out, nil
}
