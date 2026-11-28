package store

import (
	"context"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// Point is one bucket of a time series.
type Point struct {
	T   time.Time `json:"t"`
	In  uint64    `json:"in"`
	Out uint64    `json:"out"`
}

// Talker is a source/destination pair with its volume.
type Talker struct {
	Src     string `json:"src"`
	Dst     string `json:"dst"`
	Proto   uint8  `json:"proto"`
	Port    uint16 `json:"port"`
	Bytes   uint64 `json:"bytes"`
	Packets uint64 `json:"packets"`
	Flows   uint64 `json:"flows"`
}

// Overview is the dashboard summary.
type Overview struct {
	From       time.Time `json:"from"`
	To         time.Time `json:"to"`
	Bytes      uint64    `json:"bytes"`
	Packets    uint64    `json:"packets"`
	Flows      uint64    `json:"flows"`
	Hosts      uint64    `json:"hosts"`
	BucketSecs int       `json:"bucket_secs"`
	Series     []Point   `json:"series"`
	Top        []Talker  `json:"top"`
	// Services is traffic per protocol and service port, busiest first.
	Services []Service `json:"services"`
	// Transports is traffic per IP protocol (TCP, UDP, ICMP, ...).
	Transports []Service `json:"transports"`
}

// Service is the traffic of one protocol/port combination. Port is 0 for
// protocols without ports and in the per-protocol totals.
type Service struct {
	Proto   uint8  `json:"proto"`
	Port    uint16 `json:"port"`
	Bytes   uint64 `json:"bytes"`
	Packets uint64 `json:"packets"`
	Flows   uint64 `json:"flows"`
	Hosts   uint64 `json:"hosts"`
}

// Peer is one remote party of an IP with what was exchanged.
type Peer struct {
	Addr      string    `json:"addr"`
	Proto     uint8     `json:"proto"`
	Port      uint16    `json:"port"`
	BytesOut  uint64    `json:"bytes_out"`
	BytesIn   uint64    `json:"bytes_in"`
	Packets   uint64    `json:"packets"`
	Flows     uint64    `json:"flows"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

// IPReport is everything the IP lookup page shows.
type IPReport struct {
	IP        string    `json:"ip"`
	From      time.Time `json:"from"`
	To        time.Time `json:"to"`
	BytesOut  uint64    `json:"bytes_out"`
	BytesIn   uint64    `json:"bytes_in"`
	Flows     uint64    `json:"flows"`
	Peers     uint64    `json:"peers"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	// MAC and VLAN as last reported by the exporter, when present.
	MAC        string    `json:"mac,omitempty"`
	VLAN       uint16    `json:"vlan,omitempty"`
	BucketSecs int       `json:"bucket_secs"`
	Timeline   []Point   `json:"timeline"`
	TopPeers   []Peer    `json:"top_peers"`
	Services   []Service `json:"services"`
}

// FlowRow is a single stored flow.
type FlowRow struct {
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Src      string    `json:"src"`
	Dst      string    `json:"dst"`
	SrcPort  uint16    `json:"src_port"`
	DstPort  uint16    `json:"dst_port"`
	Proto    uint8     `json:"proto"`
	Bytes    uint64    `json:"bytes"`
	Packets  uint64    `json:"packets"`
	Exporter string    `json:"exporter"`
}

// Filter selects the flows a query looks at.
type Filter struct {
	From, To time.Time
	// Proto limits to one IP protocol number (6 TCP, 17 UDP, 1 ICMP), if set.
	Proto *uint8
	// Port limits to flows with this source or destination port, if set.
	Port *uint16
}

// NewFilter covers the last window up to now.
func NewFilter(window time.Duration) Filter {
	to := time.Now().UTC()
	return Filter{From: to.Add(-window), To: to}
}

// Window is the length of the filter's time range.
func (f Filter) Window() time.Duration { return f.To.Sub(f.From) }

// Narrowed reports whether a protocol or port filter is set.
func (f Filter) Narrowed() bool { return f.Proto != nil || f.Port != nil }

// where returns the SQL condition and its arguments.
func (f Filter) where() (string, []any) {
	q := "received >= ? AND received < ?"
	args := []any{f.From, f.To}
	if f.Proto != nil {
		q += " AND proto = ?"
		args = append(args, *f.Proto)
	}
	if f.Port != nil {
		q += " AND (src_port = ? OR dst_port = ?)"
		args = append(args, *f.Port, *f.Port)
	}
	return q, args
}

func bucketFor(d time.Duration) int {
	switch {
	case d <= time.Hour:
		return 60
	case d <= 24*time.Hour:
		return 600
	case d <= 7*24*time.Hour:
		return 3600
	default:
		return 6 * 3600
	}
}

func show(a netip.Addr) string { return a.Unmap().String() }

// servicePort picks the port that most likely identifies the service: the
// lower one when it is a well-known or registered port, else the destination.
const servicePort = `if(least(src_port, dst_port) < 49152, least(src_port, dst_port), dst_port)`

func cat(args ...[]any) []any {
	var out []any
	for _, a := range args {
		out = append(out, a...)
	}
	return out
}

// Overview returns totals, a traffic series, top talkers and top services.
func (s *Store) Overview(ctx context.Context, f Filter) (Overview, error) {
	ov := Overview{From: f.From, To: f.To, BucketSecs: bucketFor(f.Window())}
	w, args := f.where()

	row := s.conn.QueryRow(ctx, fmt.Sprintf(`
		SELECT sum(bytes * sampling_rate), sum(packets * sampling_rate), count(),
		       uniqExact(src_addr)
		FROM %s.flows WHERE %s`, s.db, w), args...)
	if err := row.Scan(&ov.Bytes, &ov.Packets, &ov.Flows, &ov.Hosts); err != nil {
		return ov, err
	}

	// The per-minute rollup has no protocol or port, so a filtered graph
	// is computed from the raw flows instead.
	var series string
	var sargs []any
	if f.Narrowed() {
		series = fmt.Sprintf(`
			SELECT toStartOfInterval(received, INTERVAL %d SECOND) AS t, sum(bytes * sampling_rate)
			FROM %s.flows WHERE %s GROUP BY t ORDER BY t`, ov.BucketSecs, s.db, w)
		sargs = args
	} else {
		series = fmt.Sprintf(`
			SELECT toStartOfInterval(minute, INTERVAL %d SECOND) AS t, sum(bytes)
			FROM %s.traffic_1m WHERE minute >= ? AND minute < ?
			GROUP BY t ORDER BY t`, ov.BucketSecs, s.db)
		sargs = []any{f.From, f.To}
	}
	rows, err := s.conn.Query(ctx, series, sargs...)
	if err != nil {
		return ov, err
	}
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.T, &p.In); err != nil {
			rows.Close()
			return ov, err
		}
		ov.Series = append(ov.Series, p)
	}
	rows.Close()

	rows, err = s.conn.Query(ctx, fmt.Sprintf(`
		SELECT src_addr, dst_addr, proto, %s AS port,
		       sum(bytes * sampling_rate) AS b, sum(packets * sampling_rate), count()
		FROM %s.flows WHERE %s
		GROUP BY src_addr, dst_addr, proto, port
		ORDER BY b DESC LIMIT 15`, servicePort, s.db, w), args...)
	if err != nil {
		return ov, err
	}
	for rows.Next() {
		var t Talker
		var src, dst netip.Addr
		if err := rows.Scan(&src, &dst, &t.Proto, &t.Port, &t.Bytes, &t.Packets, &t.Flows); err != nil {
			rows.Close()
			return ov, err
		}
		t.Src, t.Dst = show(src), show(dst)
		ov.Top = append(ov.Top, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return ov, err
	}

	if ov.Services, err = s.services(ctx, servicePort, w, args, 20); err != nil {
		return ov, err
	}
	ov.Transports, err = s.services(ctx, "0", w, args, 10)
	return ov, err
}

// services groups flows by protocol and port expression.
func (s *Store) services(ctx context.Context, portExpr, where string, args []any, limit int) ([]Service, error) {
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT proto, if(proto IN (6, 17, 132), toUInt16(%s), toUInt16(0)) AS port,
		       sum(bytes * sampling_rate) AS b, sum(packets * sampling_rate), count(), uniq(src_addr)
		FROM %s.flows WHERE %s
		GROUP BY proto, port ORDER BY b DESC LIMIT %d`, portExpr, s.db, where, limit), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Service
	for rows.Next() {
		var v Service
		if err := rows.Scan(&v.Proto, &v.Port, &v.Bytes, &v.Packets, &v.Flows, &v.Hosts); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// IP returns the activity of one address in the filter's range.
func (s *Store) IP(ctx context.Context, ip netip.Addr, f Filter) (IPReport, error) {
	r := IPReport{IP: ip.String(), From: f.From, To: f.To, BucketSecs: bucketFor(f.Window())}
	a := v6(ip)
	w, fargs := f.where()
	w += " AND (src_addr = ? OR dst_addr = ?)"
	wargs := cat(fargs, []any{a, a})

	row := s.conn.QueryRow(ctx, fmt.Sprintf(`
		SELECT sumIf(bytes * sampling_rate, src_addr = ?), sumIf(bytes * sampling_rate, dst_addr = ?),
		       count(), uniqExact(if(src_addr = ?, dst_addr, src_addr)),
		       min(flow_start), max(flow_end),
		       argMaxIf(src_mac, received, src_addr = ? AND src_mac != 0),
		       argMaxIf(vlan, received, src_addr = ? AND vlan != 0)
		FROM %s.flows WHERE %s`, s.db, w), cat([]any{a, a, a, a, a}, wargs)...)
	var mac uint64
	if err := row.Scan(&r.BytesOut, &r.BytesIn, &r.Flows, &r.Peers, &r.FirstSeen, &r.LastSeen, &mac, &r.VLAN); err != nil {
		return r, err
	}
	if mac != 0 {
		r.MAC = FormatMAC(mac)
	}
	if r.Flows == 0 {
		r.FirstSeen, r.LastSeen = time.Time{}, time.Time{}
		return r, nil
	}

	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT toStartOfInterval(received, INTERVAL %d SECOND) AS t,
		       sumIf(bytes * sampling_rate, dst_addr = ?), sumIf(bytes * sampling_rate, src_addr = ?)
		FROM %s.flows WHERE %s
		GROUP BY t ORDER BY t`, r.BucketSecs, s.db, w), cat([]any{a, a}, wargs)...)
	if err != nil {
		return r, err
	}
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.T, &p.In, &p.Out); err != nil {
			rows.Close()
			return r, err
		}
		r.Timeline = append(r.Timeline, p)
	}
	rows.Close()

	rows, err = s.conn.Query(ctx, fmt.Sprintf(`
		SELECT if(src_addr = ?, dst_addr, src_addr) AS peer, proto, %s AS port,
		       sumIf(bytes * sampling_rate, src_addr = ?) AS bout,
		       sumIf(bytes * sampling_rate, dst_addr = ?) AS bin,
		       sum(packets * sampling_rate), count(), min(flow_start), max(flow_end)
		FROM %s.flows WHERE %s
		GROUP BY peer, proto, port
		ORDER BY bout + bin DESC LIMIT 40`, servicePort, s.db, w), cat([]any{a, a, a}, wargs)...)
	if err != nil {
		return r, err
	}
	for rows.Next() {
		var p Peer
		var peer netip.Addr
		if err := rows.Scan(&peer, &p.Proto, &p.Port, &p.BytesOut, &p.BytesIn, &p.Packets, &p.Flows, &p.FirstSeen, &p.LastSeen); err != nil {
			rows.Close()
			return r, err
		}
		p.Addr = show(peer)
		r.TopPeers = append(r.TopPeers, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return r, err
	}
	r.Services, err = s.services(ctx, servicePort, w, wargs, 12)
	return r, err
}

// Flows lists raw flows of ip, optionally only those with peer.
func (s *Store) Flows(ctx context.Context, ip netip.Addr, peer *netip.Addr, f Filter, limit int) ([]FlowRow, error) {
	a := v6(ip)
	w, fargs := f.where()
	w += " AND (src_addr = ? OR dst_addr = ?)"
	args := cat(fargs, []any{a, a})
	if peer != nil {
		p := v6(*peer)
		w += " AND (src_addr = ? OR dst_addr = ?)"
		args = append(args, p, p)
	}
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT flow_start, flow_end, src_addr, dst_addr, src_port, dst_port, proto,
		       bytes * sampling_rate, packets * sampling_rate, exporter
		FROM %s.flows WHERE %s
		ORDER BY flow_start DESC LIMIT %d`, s.db, w, limit), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []FlowRow
	for rows.Next() {
		var fr FlowRow
		var src, dst, exp netip.Addr
		if err := rows.Scan(&fr.Start, &fr.End, &src, &dst, &fr.SrcPort, &fr.DstPort, &fr.Proto, &fr.Bytes, &fr.Packets, &exp); err != nil {
			return nil, err
		}
		fr.Src, fr.Dst, fr.Exporter = show(src), show(dst), show(exp)
		res = append(res, fr)
	}
	return res, rows.Err()
}

// AddrVolume is the traffic between your network and one internet address,
// split by who started the connection.
type AddrVolume struct {
	Addr     netip.Addr
	Bytes    uint64 // OutBytes + InBytes
	Flows    uint64
	OutBytes uint64 // connections your network started (both directions of them)
	OutFlows uint64
	InBytes  uint64 // connections the internet address started
	InFlows  uint64
}

// localSrc: the source is on your network (private range, or a LAN MAC).
var localSrc = "(" + privateExpr("src_addr") + " OR src_mac != 0)"

// srcStarted guesses who opened the connection: the side with the higher,
// ephemeral port. For a reply flow the destination started it.
const srcStarted = "(dst_port <= src_port)"

// RemoteAddrs returns the busiest internet addresses with inbound and
// outbound connection volume. Flows between two local addresses are left out.
func (s *Store) RemoteAddrs(ctx context.Context, f Filter, limit int) ([]AddrVolume, error) {
	w, args := f.where()
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT if(loc, dst_addr, src_addr) AS remote,
		       sumIf(b, outbound) AS ob, countIf(outbound) AS ofl,
		       sumIf(b, NOT outbound) AS ib, countIf(NOT outbound) AS ifl
		FROM (
			SELECT src_addr, dst_addr, bytes * sampling_rate AS b,
			       %[3]s AS loc, (loc = %[4]s) AS outbound
			FROM %[1]s.flows WHERE %[2]s
		)
		WHERE NOT (loc AND %[5]s)
		GROUP BY remote ORDER BY ob + ib DESC LIMIT %[6]d`, s.db, w, localSrc, srcStarted, privateExpr("dst_addr"), limit), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AddrVolume
	for rows.Next() {
		var v AddrVolume
		if err := rows.Scan(&v.Addr, &v.OutBytes, &v.OutFlows, &v.InBytes, &v.InFlows); err != nil {
			return nil, err
		}
		v.Addr = v.Addr.Unmap()
		v.Bytes, v.Flows = v.OutBytes+v.InBytes, v.OutFlows+v.InFlows
		out = append(out, v)
	}
	return out, rows.Err()
}

// Binding is one address a device (MAC) used, or one device an address
// belonged to, with when it was seen.
type Binding struct {
	Addr      string    `json:"addr,omitempty"`
	MAC       string    `json:"mac,omitempty"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	Flows     uint64    `json:"flows"`
	Bytes     uint64    `json:"bytes"`
}

// FormatMAC prints a MAC stored as UInt64.
func FormatMAC(m uint64) string {
	return fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x",
		byte(m>>40), byte(m>>32), byte(m>>24), byte(m>>16), byte(m>>8), byte(m))
}

// ParseMAC accepts aa:bb:cc:dd:ee:ff, aa-bb-..., or aabbccddeeff.
func ParseMAC(s string) (uint64, bool) {
	s = strings.NewReplacer(":", "", "-", "", ".", "").Replace(strings.TrimSpace(s))
	if len(s) != 12 {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 16, 64)
	return v, err == nil
}

// MACHistory lists which addresses a device used as source, newest first.
// The source side is used because the gateway's own MAC shows up as the
// destination MAC of everything that leaves the network.
func (s *Store) MACHistory(ctx context.Context, mac uint64, f Filter) ([]Binding, error) {
	w, args := f.where()
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT src_addr, min(received), max(received), count(), sum(bytes * sampling_rate)
		FROM %s.flows WHERE %s AND src_mac = ?
		GROUP BY src_addr ORDER BY max(received) DESC LIMIT 200`, s.db, w), append(args, mac)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Binding
	for rows.Next() {
		var b Binding
		var a netip.Addr
		if err := rows.Scan(&a, &b.FirstSeen, &b.LastSeen, &b.Flows, &b.Bytes); err != nil {
			return nil, err
		}
		b.Addr = show(a)
		out = append(out, b)
	}
	return out, rows.Err()
}

// IPDevices lists which devices (MACs) sent traffic from ip, newest first.
func (s *Store) IPDevices(ctx context.Context, ip netip.Addr, f Filter) ([]Binding, error) {
	w, args := f.where()
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT src_mac, min(received), max(received), count(), sum(bytes * sampling_rate)
		FROM %s.flows WHERE %s AND src_addr = ? AND src_mac != 0
		GROUP BY src_mac ORDER BY max(received) DESC LIMIT 50`, s.db, w), append(args, v6(ip))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Binding
	for rows.Next() {
		var b Binding
		var m uint64
		if err := rows.Scan(&m, &b.FirstSeen, &b.LastSeen, &b.Flows, &b.Bytes); err != nil {
			return nil, err
		}
		b.MAC = FormatMAC(m)
		out = append(out, b)
	}
	return out, rows.Err()
}
