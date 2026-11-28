package store

import (
	"context"
	"fmt"
	"net/netip"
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
	MAC        string  `json:"mac,omitempty"`
	VLAN       uint16  `json:"vlan,omitempty"`
	BucketSecs int     `json:"bucket_secs"`
	Timeline   []Point `json:"timeline"`
	TopPeers   []Peer  `json:"top_peers"`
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

// serviceport picks the port that most likely identifies the service.
const servicePort = `if(least(src_port, dst_port) < 49152, least(src_port, dst_port), dst_port)`

// Overview returns totals, a traffic series and the top talkers for the window.
func (s *Store) Overview(ctx context.Context, window time.Duration) (Overview, error) {
	to := time.Now().UTC()
	from := to.Add(-window)
	ov := Overview{From: from, To: to, BucketSecs: bucketFor(window)}

	row := s.conn.QueryRow(ctx, fmt.Sprintf(`
		SELECT sum(bytes * sampling_rate), sum(packets * sampling_rate), count(),
		       uniqExact(src_addr)
		FROM %s.flows WHERE received >= ? AND received < ?`, s.db), from, to)
	if err := row.Scan(&ov.Bytes, &ov.Packets, &ov.Flows, &ov.Hosts); err != nil {
		return ov, err
	}

	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT toStartOfInterval(minute, INTERVAL %d SECOND) AS t, sum(bytes)
		FROM %s.traffic_1m WHERE minute >= ? AND minute < ?
		GROUP BY t ORDER BY t`, ov.BucketSecs, s.db), from, to)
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
		FROM %s.flows WHERE received >= ? AND received < ?
		GROUP BY src_addr, dst_addr, proto, port
		ORDER BY b DESC LIMIT 15`, servicePort, s.db), from, to)
	if err != nil {
		return ov, err
	}
	defer rows.Close()
	for rows.Next() {
		var t Talker
		var src, dst netip.Addr
		if err := rows.Scan(&src, &dst, &t.Proto, &t.Port, &t.Bytes, &t.Packets, &t.Flows); err != nil {
			return ov, err
		}
		t.Src, t.Dst = show(src), show(dst)
		ov.Top = append(ov.Top, t)
	}
	return ov, rows.Err()
}

// IP returns the activity of one address in the window.
func (s *Store) IP(ctx context.Context, ip netip.Addr, window time.Duration) (IPReport, error) {
	to := time.Now().UTC()
	from := to.Add(-window)
	r := IPReport{IP: ip.String(), From: from, To: to, BucketSecs: bucketFor(window)}
	a := v6(ip)

	row := s.conn.QueryRow(ctx, fmt.Sprintf(`
		SELECT sumIf(bytes * sampling_rate, src_addr = ?), sumIf(bytes * sampling_rate, dst_addr = ?),
		       count(), uniqExact(if(src_addr = ?, dst_addr, src_addr)),
		       min(flow_start), max(flow_end),
		       argMaxIf(src_mac, received, src_addr = ? AND src_mac != 0),
		       argMaxIf(vlan, received, src_addr = ? AND vlan != 0)
		FROM %s.flows
		WHERE received >= ? AND received < ? AND (src_addr = ? OR dst_addr = ?)`, s.db),
		a, a, a, a, a, from, to, a, a)
	var mac uint64
	if err := row.Scan(&r.BytesOut, &r.BytesIn, &r.Flows, &r.Peers, &r.FirstSeen, &r.LastSeen, &mac, &r.VLAN); err != nil {
		return r, err
	}
	if mac != 0 {
		r.MAC = fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x",
			byte(mac>>40), byte(mac>>32), byte(mac>>24), byte(mac>>16), byte(mac>>8), byte(mac))
	}
	if r.Flows == 0 {
		r.FirstSeen, r.LastSeen = time.Time{}, time.Time{}
		return r, nil
	}

	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT toStartOfInterval(received, INTERVAL %d SECOND) AS t,
		       sumIf(bytes * sampling_rate, dst_addr = ?), sumIf(bytes * sampling_rate, src_addr = ?)
		FROM %s.flows
		WHERE received >= ? AND received < ? AND (src_addr = ? OR dst_addr = ?)
		GROUP BY t ORDER BY t`, r.BucketSecs, s.db), a, a, from, to, a, a)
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
		FROM %s.flows
		WHERE received >= ? AND received < ? AND (src_addr = ? OR dst_addr = ?)
		GROUP BY peer, proto, port
		ORDER BY bout + bin DESC LIMIT 40`, servicePort, s.db), a, a, a, from, to, a, a)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Peer
		var peer netip.Addr
		if err := rows.Scan(&peer, &p.Proto, &p.Port, &p.BytesOut, &p.BytesIn, &p.Packets, &p.Flows, &p.FirstSeen, &p.LastSeen); err != nil {
			return r, err
		}
		p.Addr = show(peer)
		r.TopPeers = append(r.TopPeers, p)
	}
	return r, rows.Err()
}

// Flows lists raw flows of ip, optionally only those with peer.
func (s *Store) Flows(ctx context.Context, ip netip.Addr, peer *netip.Addr, window time.Duration, limit int) ([]FlowRow, error) {
	to := time.Now().UTC()
	from := to.Add(-window)
	a := v6(ip)
	q := fmt.Sprintf(`
		SELECT flow_start, flow_end, src_addr, dst_addr, src_port, dst_port, proto,
		       bytes * sampling_rate, packets * sampling_rate, exporter
		FROM %s.flows
		WHERE received >= ? AND received < ? AND (src_addr = ? OR dst_addr = ?)`, s.db)
	args := []any{from, to, a, a}
	if peer != nil {
		p := v6(*peer)
		q += ` AND (src_addr = ? OR dst_addr = ?)`
		args = append(args, p, p)
	}
	q += fmt.Sprintf(" ORDER BY flow_start DESC LIMIT %d", limit)
	rows, err := s.conn.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []FlowRow
	for rows.Next() {
		var f FlowRow
		var src, dst, exp netip.Addr
		if err := rows.Scan(&f.Start, &f.End, &src, &dst, &f.SrcPort, &f.DstPort, &f.Proto, &f.Bytes, &f.Packets, &exp); err != nil {
			return nil, err
		}
		f.Src, f.Dst, f.Exporter = show(src), show(dst), show(exp)
		res = append(res, f)
	}
	return res, rows.Err()
}
