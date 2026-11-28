// Package detect turns stored flows into alerts. It runs a few cheap
// detectors on a schedule:
//
//   - threat intel: traffic with addresses on public malware/C2 blocklists
//   - port and host scans from devices on your network
//   - beaconing: very regular small connections to one destination
//   - first seen: a new device, or traffic to a new country or network (ASN)
//   - upload spikes: a device sends far more to the internet than it normally does
//
// Detection only signals; nothing is blocked.
package detect

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rhisijmuiden/netflow-server/internal/geo"
	"github.com/rhisijmuiden/netflow-server/internal/intel"
	"github.com/rhisijmuiden/netflow-server/internal/store"
)

// Settings tune the detectors. The defaults suit a home or small office.
type Settings struct {
	PortScanPorts   int           // distinct ports from one source to one host
	HostScanHosts   int           // distinct hosts from one source on one port
	LearningPeriod  time.Duration // no first-seen alerts while the baseline is built
	UploadMinBytes  uint64        // an hourly upload below this is never a spike
	BeaconMaxCV     float64       // coefficient of variation of the intervals
	BeaconMinPeriod time.Duration
	BeaconMaxPeriod time.Duration
}

// Defaults are used for zero values.
var Defaults = Settings{
	PortScanPorts:   100,
	HostScanHosts:   50,
	LearningPeriod:  7 * 24 * time.Hour,
	UploadMinBytes:  500 << 20,
	BeaconMaxCV:     0.2,
	BeaconMinPeriod: 30 * time.Second,
	BeaconMaxPeriod: time.Hour,
}

// Engine runs the detectors.
type Engine struct {
	st    *store.Store
	geo   *geo.DB
	intel *intel.DB
	log   *slog.Logger
	set   Settings

	// OnAlert, when set, is called with every batch of new alerts
	// (used for e-mail and webhook notifications).
	OnAlert func([]store.Alert)
	// DeviceName, when set, names a MAC address (from UniFi).
	DeviceName func(mac string) string

	mu      sync.Mutex
	recent  map[string]time.Time // dedupe key -> last alert
	known   map[string]map[string]bool
	install time.Time
	last    map[string]time.Time // detector -> end of the window it covered
}

// New creates an engine; Run starts it.
func New(st *store.Store, g *geo.DB, in *intel.DB, set Settings, log *slog.Logger) *Engine {
	d := Defaults
	if set.PortScanPorts > 0 {
		d.PortScanPorts = set.PortScanPorts
	}
	if set.HostScanHosts > 0 {
		d.HostScanHosts = set.HostScanHosts
	}
	if set.LearningPeriod > 0 {
		d.LearningPeriod = set.LearningPeriod
	}
	if set.UploadMinBytes > 0 {
		d.UploadMinBytes = set.UploadMinBytes
	}
	return &Engine{st: st, geo: g, intel: in, log: log, set: d,
		recent: map[string]time.Time{}, known: map[string]map[string]bool{}, last: map[string]time.Time{}}
}

// How long the same finding stays quiet after an alert.
const (
	quietShort = 6 * time.Hour
	quietLong  = 24 * time.Hour
)

type job struct {
	name  string
	every time.Duration
	run   func(ctx context.Context, from, to time.Time) ([]store.Alert, error)
	// window is how far back the first run looks.
	window time.Duration
}

// Run blocks until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	if err := e.init(ctx); err != nil {
		e.log.Warn("detect: init", "err", err)
	}
	jobs := []job{
		{"threat", time.Minute, e.threats, 10 * time.Minute},
		{"scan", time.Minute, e.scans, 5 * time.Minute},
		{"firstseen", 15 * time.Minute, e.firstSeen, 20 * time.Minute},
		{"beacon", 15 * time.Minute, e.beacons, 6 * time.Hour},
		{"upload", time.Hour, e.uploads, time.Hour},
	}
	next := map[string]time.Time{}
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		now := time.Now().UTC()
		for _, j := range jobs {
			if now.Before(next[j.name]) {
				continue
			}
			next[j.name] = now.Add(j.every)
			// Leave the last 30 s out: flows are written in batches.
			to := now.Add(-30 * time.Second)
			from := e.last[j.name]
			switch j.name {
			case "beacon", "scan":
				from = to.Add(-j.window) // sliding window, dedupe keeps it quiet
			case "upload":
				to = now.Truncate(time.Hour)
				from = to.Add(-time.Hour)
			default:
				if from.IsZero() || to.Sub(from) > 2*j.window {
					from = to.Add(-j.window)
				}
			}
			if !to.After(from) {
				continue
			}
			alerts, err := j.run(ctx, from, to)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				e.log.Warn("detect: "+j.name, "err", err)
				continue
			}
			e.last[j.name] = to
			e.emit(ctx, alerts)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (e *Engine) init(ctx context.Context) error {
	rec, err := e.st.RecentDedupe(ctx, time.Now().Add(-quietLong))
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.recent = rec
	e.mu.Unlock()

	inst, err := e.st.Known(ctx, "install")
	if err != nil {
		return err
	}
	for _, t := range inst {
		if e.install.IsZero() || t.Before(e.install) {
			e.install = t
		}
	}
	if e.install.IsZero() {
		e.install = time.Now().UTC()
		if err := e.st.AddKnown(ctx, []store.KnownValue{{Kind: "install", Value: "install", FirstSeen: e.install}}); err != nil {
			return err
		}
	}
	for _, kind := range []string{"device", "country", "asn"} {
		m, err := e.st.Known(ctx, kind)
		if err != nil {
			return err
		}
		set := make(map[string]bool, len(m))
		for v := range m {
			set[v] = true
		}
		e.known[kind] = set
	}
	return nil
}

// Learning reports whether first-seen alerts are still held back.
func (e *Engine) Learning() (bool, time.Time) {
	until := e.install.Add(e.set.LearningPeriod)
	return time.Now().Before(until), until
}

// fresh reports whether key has not alerted within quiet, and marks it.
func (e *Engine) fresh(key string, quiet time.Duration, now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if t, ok := e.recent[key]; ok && now.Sub(t) < quiet {
		return false
	}
	e.recent[key] = now
	if len(e.recent) > 100000 {
		for k, t := range e.recent {
			if now.Sub(t) > quietLong {
				delete(e.recent, k)
			}
		}
	}
	return true
}

func (e *Engine) emit(ctx context.Context, alerts []store.Alert) {
	if len(alerts) == 0 {
		return
	}
	if err := e.st.InsertAlerts(ctx, alerts); err != nil {
		e.log.Warn("detect: store alerts", "err", err)
		return
	}
	for _, a := range alerts {
		e.log.Info("alert", "kind", a.Kind, "severity", a.Severity, "title", a.Title)
	}
	if e.OnAlert != nil {
		e.OnAlert(alerts)
	}
}

func newAlert(kind, sev, dedupe, title string, detail map[string]any) store.Alert {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	a := store.Alert{ID: hex.EncodeToString(b), TS: time.Now().UTC(), Kind: kind, Severity: sev, Title: title, Dedupe: dedupe}
	if len(detail) > 0 {
		if j, err := json.Marshal(detail); err == nil {
			a.Detail = string(j)
		}
	}
	return a
}

// local reports whether a flow side is on your network.
func local(a netip.Addr, mac uint64) bool { return mac != 0 || geo.IsPrivate(a) }

// ---- threat intel ----

func (e *Engine) threats(ctx context.Context, from, to time.Time) ([]store.Alert, error) {
	if e.intel == nil {
		return nil, nil
	}
	addrs, err := e.st.Addrs(ctx, from, to)
	if err != nil {
		return nil, err
	}
	listed := map[netip.Addr][]intel.Match{}
	var hits []netip.Addr
	for _, a := range addrs {
		if m := e.intel.Lookup(a); len(m) > 0 {
			listed[a] = m
			if len(hits) < 500 {
				hits = append(hits, a)
			}
		}
	}
	if len(hits) == 0 {
		return nil, nil
	}
	conns, err := e.st.ConnsWith(ctx, from, to, hits)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var out []store.Alert
	for _, c := range conns {
		if m, ok := listed[c.Dst]; ok && local(c.Src, c.SrcMAC) {
			sev, feeds := worst(m)
			if !e.fresh("threat:"+c.Src.String()+">"+c.Dst.String(), quietShort, now) {
				continue
			}
			a := newAlert("threat", sev, "threat:"+c.Src.String()+">"+c.Dst.String(),
				fmt.Sprintf("%s contacted %s, listed by %s", c.Src, c.Dst, strings.Join(feeds, ", ")),
				map[string]any{"feeds": feeds, "bytes": c.Bytes, "flows": c.Flows, "direction": "outbound", "mac": mac(c.SrcMAC)})
			a.Src, a.Dst, a.Port, a.Proto = c.Src.String(), c.Dst.String(), c.DstPort, c.Proto
			out = append(out, a)
		} else if m, ok := listed[c.Src]; ok && !local(c.Src, c.SrcMAC) {
			// Listed hosts knocking on the door are common; one quiet note a day.
			_, feeds := worst(m)
			if !e.fresh("threat-in:"+c.Src.String(), quietLong, now) {
				continue
			}
			a := newAlert("threat", "info", "threat-in:"+c.Src.String(),
				fmt.Sprintf("Traffic from %s, listed by %s", c.Src, strings.Join(feeds, ", ")),
				map[string]any{"feeds": feeds, "bytes": c.Bytes, "flows": c.Flows, "direction": "inbound"})
			a.Src, a.Dst, a.Port, a.Proto = c.Src.String(), c.Dst.String(), c.DstPort, c.Proto
			out = append(out, a)
		}
	}
	return out, nil
}

func worst(ms []intel.Match) (string, []string) {
	sev := "info"
	var names []string
	for _, m := range ms {
		if store.SeverityAtLeast(m.Severity, sev) {
			sev = m.Severity
		}
		names = append(names, m.FeedName)
	}
	return sev, names
}

func mac(m uint64) string {
	if m == 0 {
		return ""
	}
	return store.FormatMAC(m)
}

// ---- scans ----

func (e *Engine) scans(ctx context.Context, from, to time.Time) ([]store.Alert, error) {
	ports, err := e.st.PortScans(ctx, from, to, e.set.PortScanPorts)
	if err != nil {
		return nil, err
	}
	hosts, err := e.st.HostScans(ctx, from, to, e.set.HostScanHosts)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var out []store.Alert
	for _, h := range ports {
		if !local(h.Src, h.SrcMAC) {
			continue
		}
		key := "portscan:" + h.Src.String() + ">" + h.Dst.String()
		if !e.fresh(key, quietShort, now) {
			continue
		}
		a := newAlert("port_scan", "warning", key,
			fmt.Sprintf("%s probed %d ports on %s", h.Src, h.Count, h.Dst),
			map[string]any{"ports": h.Count, "flows": h.Flows, "mac": mac(h.SrcMAC), "window_min": int(to.Sub(from).Minutes())})
		a.Src, a.Dst = h.Src.String(), h.Dst.String()
		out = append(out, a)
	}
	for _, h := range hosts {
		if !local(h.Src, h.SrcMAC) {
			continue
		}
		key := fmt.Sprintf("hostscan:%s:%d", h.Src, h.Port)
		if !e.fresh(key, quietShort, now) {
			continue
		}
		a := newAlert("host_scan", "warning", key,
			fmt.Sprintf("%s contacted %d hosts on port %d", h.Src, h.Count, h.Port),
			map[string]any{"hosts": h.Count, "flows": h.Flows, "mac": mac(h.SrcMAC), "window_min": int(to.Sub(from).Minutes())})
		a.Src, a.Port = h.Src.String(), h.Port
		out = append(out, a)
	}
	return out, nil
}

// ---- beaconing ----

// maxBeaconPeers: a source with more regular partners than this is treated
// as a peer-to-peer app, not as malware.
const maxBeaconPeers = 4

// Regularity describes the gaps between connection starts.
type Regularity struct {
	N      int     // number of gaps
	Mean   float64 // seconds
	CV     float64 // standard deviation / mean
	Jitter float64 // seconds
}

// Measure computes the regularity of sorted start times (unix ms). Starts
// less than a second apart count as one connection (a flow split in two).
func Measure(starts []int64) Regularity {
	var gaps []float64
	prev := int64(math.MinInt64)
	for _, s := range starts {
		if prev != math.MinInt64 {
			if d := s - prev; d >= 1000 {
				gaps = append(gaps, float64(d)/1000)
			} else {
				continue
			}
		}
		prev = s
	}
	if len(gaps) == 0 {
		return Regularity{}
	}
	// Drop the top and bottom 5% so one missed beat does not hide a beacon.
	sort.Float64s(gaps)
	if cut := len(gaps) / 20; cut > 0 {
		gaps = gaps[cut : len(gaps)-cut]
	}
	var sum float64
	for _, g := range gaps {
		sum += g
	}
	mean := sum / float64(len(gaps))
	var v float64
	for _, g := range gaps {
		v += (g - mean) * (g - mean)
	}
	sd := math.Sqrt(v / float64(len(gaps)))
	r := Regularity{N: len(gaps), Mean: mean, Jitter: sd}
	if mean > 0 {
		r.CV = sd / mean
	}
	return r
}

func (e *Engine) beacons(ctx context.Context, from, to time.Time) ([]store.Alert, error) {
	cands, err := e.st.BeaconCandidates(ctx, from, to, 12, 1000, 20000, []uint16{53, 123, 5353, 1900})
	if err != nil {
		return nil, err
	}
	type hit struct {
		c store.Series
		r Regularity
	}
	var hits []hit
	perSrc := map[string]int{}
	for _, c := range cands {
		if geo.IsPrivate(c.Dst) {
			continue
		}
		r := Measure(c.Starts)
		if r.N < 10 || r.CV > e.set.BeaconMaxCV ||
			r.Mean < e.set.BeaconMinPeriod.Seconds() || r.Mean > e.set.BeaconMaxPeriod.Seconds() {
			continue
		}
		hits = append(hits, hit{c, r})
		perSrc[fmt.Sprintf("%s/%d", c.Src, c.Proto)]++
	}
	now := time.Now()
	var out []store.Alert
	for _, h := range hits {
		c, r := h.c, h.r
		// Peer-to-peer apps (BitTorrent, games, calls) keep many peers alive
		// with regular pings. Malware talks to one or a few servers.
		if perSrc[fmt.Sprintf("%s/%d", c.Src, c.Proto)] > maxBeaconPeers {
			continue
		}
		key := fmt.Sprintf("beacon:%s>%s:%d", c.Src, c.Dst, c.Port)
		if !e.fresh(key, quietLong, now) {
			continue
		}
		sev := "info"
		var feeds []string
		if e.intel != nil {
			if m := e.intel.Lookup(c.Dst); len(m) > 0 {
				sev, feeds = worst(m)
			}
		}
		g := e.geo.Lookup(c.Dst)
		a := newAlert("beacon", sev, key,
			fmt.Sprintf("%s calls %s every %s", c.Src, c.Dst, (time.Duration(r.Mean)*time.Second).String()),
			map[string]any{"interval_s": math.Round(r.Mean), "jitter_s": math.Round(r.Jitter*10) / 10, "cv": math.Round(r.CV*1000) / 1000,
				"connections": r.N + 1, "avg_bytes": math.Round(c.AvgBytes), "country": g.Country, "org": g.Org, "feeds": feeds})
		a.Src, a.Dst, a.Port, a.Proto = c.Src.String(), c.Dst.String(), c.Port, c.Proto
		out = append(out, a)
		if len(out) >= 25 {
			break
		}
	}
	return out, nil
}

// ---- first seen ----

func (e *Engine) firstSeen(ctx context.Context, from, to time.Time) ([]store.Alert, error) {
	learning, _ := e.Learning()
	var add []store.KnownValue
	var out []store.Alert
	isNew := func(kind, value string) bool {
		set := e.known[kind]
		if set == nil {
			set = map[string]bool{}
			e.known[kind] = set
		}
		if set[value] {
			return false
		}
		set[value] = true
		return true
	}

	devs, err := e.st.Devices(ctx, from, to)
	if err != nil {
		return nil, err
	}
	for _, d := range devs {
		m := store.FormatMAC(d.MAC)
		if !isNew("device", m) {
			continue
		}
		add = append(add, store.KnownValue{Kind: "device", Value: m, Example: d.Addr.String(), FirstSeen: d.First})
		if !learning {
			label := m
			name := ""
			if e.DeviceName != nil {
				if name = e.DeviceName(m); name != "" {
					label = name + " (" + m + ")"
				}
			}
			a := newAlert("new_device", "warning", "new_device:"+m,
				fmt.Sprintf("New device %s on the network (%s)", label, d.Addr), map[string]any{"mac": m, "name": name})
			a.Src = d.Addr.String()
			out = append(out, a)
		}
	}

	if e.geo.Ready() {
		dsts, err := e.st.OutboundDsts(ctx, from, to)
		if err != nil {
			return nil, err
		}
		for _, c := range dsts {
			g := e.geo.Lookup(c.Dst)
			if g.Private {
				continue
			}
			if g.Country != "" && isNew("country", g.Country) {
				add = append(add, store.KnownValue{Kind: "country", Value: g.Country, Example: c.Dst.String(), FirstSeen: c.First})
				if !learning {
					a := newAlert("new_country", "warning", "new_country:"+g.Country,
						fmt.Sprintf("First traffic to %s (%s from %s)", g.Country, c.Dst, c.Src),
						map[string]any{"country": g.Country, "org": g.Org, "bytes": c.Bytes})
					a.Src, a.Dst = c.Src.String(), c.Dst.String()
					out = append(out, a)
				}
			}
			if g.ASN != 0 {
				as := fmt.Sprint(g.ASN)
				if isNew("asn", as) {
					add = append(add, store.KnownValue{Kind: "asn", Value: as, Example: c.Dst.String(), FirstSeen: c.First})
					if !learning {
						a := newAlert("new_asn", "info", "new_asn:"+as,
							fmt.Sprintf("First traffic to AS%d %s (%s)", g.ASN, g.Org, c.Dst),
							map[string]any{"asn": g.ASN, "org": g.Org, "country": g.Country, "bytes": c.Bytes})
						a.Src, a.Dst = c.Src.String(), c.Dst.String()
						out = append(out, a)
					}
				}
			}
		}
	}
	if err := e.st.AddKnown(ctx, add); err != nil {
		return nil, err
	}
	// Many new networks at once (e.g. just after the learning period) would
	// drown the list; keep the warnings and only a sample of the rest.
	return capInfo(out, 50), nil
}

func capInfo(as []store.Alert, n int) []store.Alert {
	var out []store.Alert
	info := 0
	for _, a := range as {
		if a.Severity == "info" {
			if info >= n {
				continue
			}
			info++
		}
		out = append(out, a)
	}
	return out
}

// ---- upload spikes ----

// Spike reports whether v stands out against a device's history: more than
// ten times its median hour and more than four standard deviations above
// its mean.
func Spike(history []float64, v float64) (bool, float64, float64) {
	if len(history) < 24 {
		return false, 0, 0
	}
	h := append([]float64(nil), history...)
	sort.Float64s(h)
	median := h[len(h)/2]
	var sum float64
	for _, x := range h {
		sum += x
	}
	mean := sum / float64(len(h))
	var vv float64
	for _, x := range h {
		vv += (x - mean) * (x - mean)
	}
	sd := math.Sqrt(vv / float64(len(h)))
	limit := math.Max(10*median, mean+4*sd)
	return v > limit, median, limit
}

func (e *Engine) uploads(ctx context.Context, from, to time.Time) ([]store.Alert, error) {
	rows, err := e.st.Uploads(ctx, to.Add(-14*24*time.Hour), to)
	if err != nil {
		return nil, err
	}
	type dev struct {
		hist  []float64
		first time.Time
		cur   *store.HourlyUpload
	}
	devs := map[uint64]*dev{}
	for i := range rows {
		r := &rows[i]
		d := devs[r.MAC]
		if d == nil {
			d = &dev{}
			devs[r.MAC] = d
		}
		if d.first.IsZero() || r.Hour.Before(d.first) {
			d.first = r.Hour
		}
		if r.Hour.Equal(from) {
			d.cur = r
		} else {
			d.hist = append(d.hist, float64(r.Bytes))
		}
	}
	now := time.Now()
	var out []store.Alert
	for m, d := range devs {
		if d.cur == nil || d.cur.Bytes < e.set.UploadMinBytes {
			continue
		}
		// Hours without traffic since the device first showed up count as zero.
		hours := int(from.Sub(d.first).Hours())
		for len(d.hist) < hours {
			d.hist = append(d.hist, 0)
		}
		spike, median, _ := Spike(d.hist, float64(d.cur.Bytes))
		if !spike {
			continue
		}
		key := "upload:" + store.FormatMAC(m) + ":" + from.Format("2006010215")
		if !e.fresh(key, quietLong, now) {
			continue
		}
		a := newAlert("upload_spike", "warning", key,
			fmt.Sprintf("%s sent %s to the internet in one hour (usually %s)", d.cur.Addr, human(d.cur.Bytes), human(uint64(median))),
			map[string]any{"mac": store.FormatMAC(m), "bytes": d.cur.Bytes, "median": uint64(median), "hour": from})
		a.Src = d.cur.Addr.String()
		out = append(out, a)
	}
	return out, nil
}

func human(b uint64) string {
	const unit = 1000
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "kMGTPE"[exp])
}
