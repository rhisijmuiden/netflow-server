package store

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"time"
)

// Alert is one detection.
type Alert struct {
	ID       string    `json:"id"`
	TS       time.Time `json:"ts"`
	Kind     string    `json:"kind"`     // threat, port_scan, host_scan, beacon, new_device, new_country, new_asn, upload_spike
	Severity string    `json:"severity"` // info, warning, critical
	Title    string    `json:"title"`
	Src      string    `json:"src,omitempty"`
	Dst      string    `json:"dst,omitempty"`
	Port     uint16    `json:"port,omitempty"`
	Proto    uint8     `json:"proto,omitempty"`
	Detail   string    `json:"detail,omitempty"` // JSON with detector specific facts
	Dedupe   string    `json:"-"`
	Acked    bool      `json:"acked"`
	AckedBy  string    `json:"acked_by,omitempty"`
	AckedAt  time.Time `json:"acked_at,omitempty"`
}

// AlertQuery selects alerts for the list.
type AlertQuery struct {
	From, To time.Time
	Kind     string
	Severity string // minimum severity
	Unacked  bool
	IP       string // src or dst
	Limit    int
}

func (s *Store) migrateAlerts(ctx context.Context) error {
	stmts := []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.alerts (
			id        String,
			ts        DateTime64(3, 'UTC'),
			kind      LowCardinality(String),
			severity  LowCardinality(String),
			title     String,
			src       String,
			dst       String,
			port      UInt16,
			proto     UInt8,
			detail    String,
			dedupe    String,
			acked     UInt8,
			acked_by  String,
			acked_at  DateTime64(3, 'UTC'),
			version   UInt64
		) ENGINE = ReplacingMergeTree(version)
		PARTITION BY toYYYYMM(ts)
		ORDER BY id
		TTL toDateTime(ts) + INTERVAL 400 DAY`, s.db),
		// What the network has seen before: devices, countries, ASNs, ports.
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.known (
			kind       LowCardinality(String),
			value      String,
			first_seen DateTime('UTC'),
			example    String
		) ENGINE = ReplacingMergeTree
		ORDER BY (kind, value)`, s.db),
	}
	for _, q := range stmts {
		if err := s.conn.Exec(ctx, q); err != nil {
			return fmt.Errorf("migrate alerts: %w", err)
		}
	}
	return nil
}

// InsertAlerts stores new alerts.
func (s *Store) InsertAlerts(ctx context.Context, alerts []Alert) error {
	if len(alerts) == 0 {
		return nil
	}
	b, err := s.conn.PrepareBatch(ctx, fmt.Sprintf("INSERT INTO %s.alerts", s.db))
	if err != nil {
		return err
	}
	for _, a := range alerts {
		if err := b.Append(a.ID, a.TS, a.Kind, a.Severity, a.Title, a.Src, a.Dst, a.Port, a.Proto, a.Detail, a.Dedupe,
			boolU8(a.Acked), a.AckedBy, a.AckedAt, uint64(time.Now().UnixNano())); err != nil {
			return err
		}
	}
	return b.Send()
}

func boolU8(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

var severityRank = map[string]int{"info": 0, "warning": 1, "critical": 2}

// SeverityAtLeast reports whether sev is min or worse.
func SeverityAtLeast(sev, min string) bool { return severityRank[sev] >= severityRank[min] }

const alertCols = `id, ts, kind, severity, title, src, dst, port, proto, detail, dedupe, acked, acked_by, acked_at`

func scanAlert(rows interface{ Scan(...any) error }) (Alert, error) {
	var a Alert
	var acked uint8
	err := rows.Scan(&a.ID, &a.TS, &a.Kind, &a.Severity, &a.Title, &a.Src, &a.Dst, &a.Port, &a.Proto, &a.Detail, &a.Dedupe, &acked, &a.AckedBy, &a.AckedAt)
	a.Acked = acked == 1
	return a, err
}

// Alerts lists alerts, newest first.
func (s *Store) Alerts(ctx context.Context, q AlertQuery) ([]Alert, error) {
	w := []string{"ts >= ?", "ts < ?"}
	args := []any{q.From, q.To}
	if q.Kind != "" {
		w = append(w, "kind = ?")
		args = append(args, q.Kind)
	}
	if q.Severity != "" {
		var sev []string
		for k := range severityRank {
			if SeverityAtLeast(k, q.Severity) {
				sev = append(sev, "'"+k+"'")
			}
		}
		w = append(w, "severity IN ("+strings.Join(sev, ",")+")")
	}
	if q.Unacked {
		w = append(w, "acked = 0")
	}
	if q.IP != "" {
		w = append(w, "(src = ? OR dst = ?)")
		args = append(args, q.IP, q.IP)
	}
	if q.Limit <= 0 || q.Limit > 2000 {
		q.Limit = 500
	}
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`SELECT %s FROM %s.alerts FINAL WHERE %s ORDER BY ts DESC LIMIT %d`,
		alertCols, s.db, strings.Join(w, " AND "), q.Limit), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Alert
	for rows.Next() {
		a, err := scanAlert(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Alert returns one alert.
func (s *Store) Alert(ctx context.Context, id string) (Alert, error) {
	row := s.conn.QueryRow(ctx, fmt.Sprintf(`SELECT %s FROM %s.alerts FINAL WHERE id = ?`, alertCols, s.db), id)
	return scanAlert(row)
}

// AckAlerts marks alerts as handled (or not).
func (s *Store) AckAlerts(ctx context.Context, ids []string, user string, acked bool) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`SELECT %s FROM %s.alerts FINAL WHERE has(?, id)`, alertCols, s.db), ids)
	if err != nil {
		return 0, err
	}
	var list []Alert
	for rows.Next() {
		a, err := scanAlert(rows)
		if err != nil {
			rows.Close()
			return 0, err
		}
		if a.Acked == acked {
			continue
		}
		a.Acked, a.AckedBy, a.AckedAt = acked, "", time.Time{}
		if acked {
			a.AckedBy, a.AckedAt = user, time.Now().UTC()
		}
		list = append(list, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return len(list), s.InsertAlerts(ctx, list)
}

// AlertCounts returns the number of open (unacknowledged) alerts per severity.
func (s *Store) AlertCounts(ctx context.Context, since time.Time) (map[string]uint64, error) {
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`SELECT severity, count() FROM %s.alerts FINAL
		WHERE ts >= ? AND acked = 0 GROUP BY severity`, s.db), since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]uint64{}
	for rows.Next() {
		var k string
		var n uint64
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

// RecentDedupe returns the newest alert time per dedupe key since t.
func (s *Store) RecentDedupe(ctx context.Context, since time.Time) (map[string]time.Time, error) {
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`SELECT dedupe, max(ts) FROM %s.alerts WHERE ts >= ? GROUP BY dedupe`, s.db), since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var k string
		var t time.Time
		if err := rows.Scan(&k, &t); err != nil {
			return nil, err
		}
		out[k] = t
	}
	return out, rows.Err()
}

// Known loads all known values of a kind with their first-seen time.
func (s *Store) Known(ctx context.Context, kind string) (map[string]time.Time, error) {
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`SELECT value, min(first_seen) FROM %s.known WHERE kind = ? GROUP BY value`, s.db), kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var v string
		var t time.Time
		if err := rows.Scan(&v, &t); err != nil {
			return nil, err
		}
		out[v] = t
	}
	return out, rows.Err()
}

// KnownValue is a value seen for the first time.
type KnownValue struct {
	Kind, Value, Example string
	FirstSeen            time.Time
}

// AddKnown remembers values.
func (s *Store) AddKnown(ctx context.Context, vals []KnownValue) error {
	if len(vals) == 0 {
		return nil
	}
	b, err := s.conn.PrepareBatch(ctx, fmt.Sprintf("INSERT INTO %s.known", s.db))
	if err != nil {
		return err
	}
	for _, v := range vals {
		if err := b.Append(v.Kind, v.Value, v.FirstSeen, v.Example); err != nil {
			return err
		}
	}
	return b.Send()
}

// ---- queries used by the detectors ----

// Addrs returns every address seen on either side in [from, to).
func (s *Store) Addrs(ctx context.Context, from, to time.Time) ([]netip.Addr, error) {
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT DISTINCT addr FROM (
			SELECT src_addr AS addr FROM %[1]s.flows WHERE received >= ? AND received < ?
			UNION ALL
			SELECT dst_addr AS addr FROM %[1]s.flows WHERE received >= ? AND received < ?)`, s.db), from, to, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []netip.Addr
	for rows.Next() {
		var a netip.Addr
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		out = append(out, a.Unmap())
	}
	return out, rows.Err()
}

// Conn is aggregated traffic between two addresses.
type Conn struct {
	Src, Dst    netip.Addr
	Proto       uint8
	DstPort     uint16
	Bytes       uint64
	Packets     uint64
	Flows       uint64
	First, Last time.Time
	SrcMAC      uint64
}

// ConnsWith returns traffic in [from, to) where one side is in addrs.
func (s *Store) ConnsWith(ctx context.Context, from, to time.Time, addrs []netip.Addr) ([]Conn, error) {
	if len(addrs) == 0 {
		return nil, nil
	}
	list := make([]string, len(addrs))
	for i, a := range addrs {
		list[i] = "'" + v6(a).String() + "'"
	}
	in := strings.Join(list, ",")
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT src_addr, dst_addr, proto, dst_port, sum(bytes * sampling_rate), sum(packets * sampling_rate), count(),
		       min(flow_start), max(flow_end), max(src_mac)
		FROM %s.flows
		WHERE received >= ? AND received < ? AND (src_addr IN (%s) OR dst_addr IN (%s))
		GROUP BY src_addr, dst_addr, proto, dst_port LIMIT 5000`, s.db, in, in), from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Conn
	for rows.Next() {
		var c Conn
		if err := rows.Scan(&c.Src, &c.Dst, &c.Proto, &c.DstPort, &c.Bytes, &c.Packets, &c.Flows, &c.First, &c.Last, &c.SrcMAC); err != nil {
			return nil, err
		}
		c.Src, c.Dst = c.Src.Unmap(), c.Dst.Unmap()
		out = append(out, c)
	}
	return out, rows.Err()
}

// ScanHit is a source that touched many ports or many hosts.
type ScanHit struct {
	Src, Dst netip.Addr // Dst is unset for host scans
	Port     uint16     // set for host scans
	Count    uint64     // distinct ports or hosts
	Flows    uint64
	SrcMAC   uint64
}

// PortScans: one source to one destination on at least minPorts ports
// below 10000 with small flows. Peer-to-peer apps talk to random high ports
// and are left out that way.
func (s *Store) PortScans(ctx context.Context, from, to time.Time, minPorts int) ([]ScanHit, error) {
	return s.scanQuery(ctx, fmt.Sprintf(`
		SELECT src_addr, dst_addr, toUInt16(0), uniqExactIf(dst_port, dst_port < 10000) AS n, count(), max(src_mac)
		FROM %s.flows WHERE received >= ? AND received < ? AND proto IN (6, 17)
		GROUP BY src_addr, dst_addr HAVING n >= %d AND avg(packets) <= 4 ORDER BY n DESC LIMIT 200`, s.db, minPorts), from, to)
}

// scanPorts are services worms and attackers sweep networks for.
const scanPorts = "21, 22, 23, 25, 80, 135, 139, 443, 445, 1433, 1883, 2375, 3306, 3389, 5432, 5900, 6379, 8080, 8443, 9200, 27017"

// HostScans: one source to at least minHosts destinations on one service
// port, with small flows (probes rather than real sessions).
func (s *Store) HostScans(ctx context.Context, from, to time.Time, minHosts int) ([]ScanHit, error) {
	return s.scanQuery(ctx, fmt.Sprintf(`
		SELECT src_addr, toIPv6('::'), dst_port, uniqExact(dst_addr) AS n, count(), max(src_mac)
		FROM %s.flows WHERE received >= ? AND received < ? AND proto IN (6, 17) AND dst_port IN (%s)
		GROUP BY src_addr, dst_port HAVING n >= %d AND avg(packets) <= 4 ORDER BY n DESC LIMIT 200`, s.db, scanPorts, minHosts), from, to)
}

func (s *Store) scanQuery(ctx context.Context, q string, from, to time.Time) ([]ScanHit, error) {
	rows, err := s.conn.Query(ctx, q, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScanHit
	for rows.Next() {
		var h ScanHit
		if err := rows.Scan(&h.Src, &h.Dst, &h.Port, &h.Count, &h.Flows, &h.SrcMAC); err != nil {
			return nil, err
		}
		h.Src, h.Dst = h.Src.Unmap(), h.Dst.Unmap()
		out = append(out, h)
	}
	return out, rows.Err()
}

// Series is a candidate for beaconing: connection start times of one pair.
type Series struct {
	Src, Dst netip.Addr
	Proto    uint8
	Port     uint16
	Starts   []int64 // unix milliseconds, sorted
	AvgBytes float64
}

// BeaconCandidates returns pairs from devices on the network (known source
// MAC) with a modest number of small flows in [from, to).
func (s *Store) BeaconCandidates(ctx context.Context, from, to time.Time, minFlows, maxFlows int, maxAvgBytes float64, skipPorts []uint16) ([]Series, error) {
	skip := make([]string, len(skipPorts))
	for i, p := range skipPorts {
		skip[i] = fmt.Sprint(p)
	}
	// A long TCP connection is exported again every minute or so; count
	// each TCP connection (source port) once, by its first start.
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT src_addr, dst_addr, proto, dst_port,
		       arraySort(groupArray(toUnixTimestamp64Milli(st))) AS starts,
		       avg(b) AS avgb
		FROM (
			SELECT src_addr, dst_addr, proto, dst_port,
			       if(proto = 6, toInt64(src_port), toUnixTimestamp64Milli(flow_start)) AS conn,
			       min(flow_start) AS st, sum(bytes * sampling_rate) AS b
			FROM %s.flows
			WHERE received >= ? AND received < ? AND src_mac != 0 AND dst_port NOT IN (%s)
			GROUP BY src_addr, dst_addr, proto, dst_port, conn
		)
		GROUP BY src_addr, dst_addr, proto, dst_port
		HAVING count() BETWEEN %d AND %d AND avgb <= %f
		LIMIT 20000`, s.db, strings.Join(skip, ","), minFlows, maxFlows, maxAvgBytes), from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Series
	for rows.Next() {
		var c Series
		if err := rows.Scan(&c.Src, &c.Dst, &c.Proto, &c.Port, &c.Starts, &c.AvgBytes); err != nil {
			return nil, err
		}
		c.Src, c.Dst = c.Src.Unmap(), c.Dst.Unmap()
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeviceSeen is a device (source MAC) with an address it used.
type DeviceSeen struct {
	MAC   uint64
	Addr  netip.Addr
	First time.Time
}

// Devices returns source MACs seen in [from, to).
func (s *Store) Devices(ctx context.Context, from, to time.Time) ([]DeviceSeen, error) {
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT src_mac, argMin(src_addr, received), min(received) FROM %s.flows
		WHERE received >= ? AND received < ? AND src_mac != 0 GROUP BY src_mac`, s.db), from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeviceSeen
	for rows.Next() {
		var d DeviceSeen
		if err := rows.Scan(&d.MAC, &d.Addr, &d.First); err != nil {
			return nil, err
		}
		d.Addr = d.Addr.Unmap()
		out = append(out, d)
	}
	return out, rows.Err()
}

// OutboundDsts returns destinations that devices on the network sent
// traffic to in [from, to), with one example source.
func (s *Store) OutboundDsts(ctx context.Context, from, to time.Time) ([]Conn, error) {
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT dst_addr, argMin(src_addr, received), sum(bytes * sampling_rate), min(received)
		FROM %s.flows WHERE received >= ? AND received < ? AND src_mac != 0
		GROUP BY dst_addr LIMIT 50000`, s.db), from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Conn
	for rows.Next() {
		var c Conn
		if err := rows.Scan(&c.Dst, &c.Src, &c.Bytes, &c.First); err != nil {
			return nil, err
		}
		c.Src, c.Dst = c.Src.Unmap(), c.Dst.Unmap()
		out = append(out, c)
	}
	return out, rows.Err()
}

// privateExpr is a ClickHouse condition that col (IPv6 column) is a
// private, CGNAT, multicast, ULA or link-local address.
func privateExpr(col string) string {
	r := func(lo, hi string) string {
		return fmt.Sprintf("%s BETWEEN toIPv6('%s') AND toIPv6('%s')", col, lo, hi)
	}
	return "(" + strings.Join([]string{
		r("::ffff:10.0.0.0", "::ffff:10.255.255.255"),
		r("::ffff:172.16.0.0", "::ffff:172.31.255.255"),
		r("::ffff:192.168.0.0", "::ffff:192.168.255.255"),
		r("::ffff:100.64.0.0", "::ffff:100.127.255.255"),
		r("::ffff:127.0.0.0", "::ffff:127.255.255.255"),
		r("::ffff:169.254.0.0", "::ffff:169.254.255.255"),
		r("::ffff:224.0.0.0", "::ffff:255.255.255.255"),
		r("fc00::", "fdff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"),
		r("fe80::", "febf:ffff:ffff:ffff:ffff:ffff:ffff:ffff"),
		col + " >= toIPv6('ff00::')",
		col + " = toIPv6('::')",
	}, " OR ") + ")"
}

// publicDst keeps traffic to the internet, so a NAS backup on the LAN is
// not an upload.
var publicDst = "NOT " + privateExpr("dst_addr")

// HourlyUpload is bytes sent by one device in one hour.
type HourlyUpload struct {
	MAC   uint64
	Hour  time.Time
	Bytes uint64
	Addr  netip.Addr
}

// Uploads returns per device and hour how much it sent in [from, to).
func (s *Store) Uploads(ctx context.Context, from, to time.Time) ([]HourlyUpload, error) {
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT src_mac, toStartOfHour(received) AS h, sum(bytes * sampling_rate), any(src_addr)
		FROM %s.flows WHERE received >= ? AND received < ? AND src_mac != 0 AND %s
		GROUP BY src_mac, h`, s.db, publicDst), from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HourlyUpload
	for rows.Next() {
		var u HourlyUpload
		if err := rows.Scan(&u.MAC, &u.Hour, &u.Bytes, &u.Addr); err != nil {
			return nil, err
		}
		u.Addr = u.Addr.Unmap()
		out = append(out, u)
	}
	return out, rows.Err()
}
