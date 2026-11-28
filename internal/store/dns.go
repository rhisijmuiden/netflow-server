package store

import (
	"context"
	"fmt"
	"net/netip"
	"time"

	"github.com/rhisijmuiden/netflow-server/internal/dnslog"
)

func (s *Store) migrateDNS(ctx context.Context) error {
	return s.conn.Exec(ctx, fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.dns_log (
		ts      DateTime64(3, 'UTC'),
		client  IPv6,
		qname   String,
		qtype   LowCardinality(String),
		rcode   LowCardinality(String),
		answers Array(IPv6),
		INDEX idx_client client TYPE bloom_filter GRANULARITY 4,
		INDEX idx_answers answers TYPE bloom_filter GRANULARITY 4
	) ENGINE = MergeTree
	PARTITION BY toYYYYMMDD(ts)
	ORDER BY (ts, client)
	TTL toDateTime(ts) + INTERVAL 30 DAY`, s.db))
}

// DNSWriter stores DNS log entries in batches until ctx ends.
func (s *Store) DNSWriter(ctx context.Context, in <-chan dnslog.Entry) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	var batch []dnslog.Entry
	flush := func() {
		if len(batch) == 0 {
			return
		}
		fctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.insertDNS(fctx, batch); err != nil {
			s.log.Warn("dnslog: store", "err", err, "entries", len(batch))
		}
		batch = batch[:0]
	}
	for {
		select {
		case <-ctx.Done():
			flush()
			return
		case e := <-in:
			batch = append(batch, e)
			if len(batch) >= 5000 {
				flush()
			}
		case <-t.C:
			flush()
		}
	}
}

func (s *Store) insertDNS(ctx context.Context, list []dnslog.Entry) error {
	b, err := s.conn.PrepareBatch(ctx, fmt.Sprintf("INSERT INTO %s.dns_log", s.db))
	if err != nil {
		return err
	}
	for _, e := range list {
		ans := make([]netip.Addr, len(e.Answers))
		for i, a := range e.Answers {
			ans[i] = v6(a)
		}
		if err := b.Append(e.TS, v6(e.Client), e.Name, e.Type, e.Rcode, ans); err != nil {
			return err
		}
	}
	return b.Send()
}

// Domain is a name with how often it was looked up.
type Domain struct {
	Name    string    `json:"name"`
	Queries uint64    `json:"queries"`
	Last    time.Time `json:"last"`
	Clients uint64    `json:"clients,omitempty"`
}

// ClientDomains lists the domains a device looked up in f.
func (s *Store) ClientDomains(ctx context.Context, client netip.Addr, f Filter, limit int) ([]Domain, error) {
	return s.domains(ctx, fmt.Sprintf(`SELECT qname, count(), max(ts), 0 FROM %s.dns_log
		WHERE ts >= ? AND ts < ? AND client = ? GROUP BY qname ORDER BY count() DESC LIMIT %d`, s.db, limit),
		f.From, f.To, v6(client))
}

// AddrDomains lists the names that resolved to an address in f (passive DNS).
func (s *Store) AddrDomains(ctx context.Context, a netip.Addr, f Filter, limit int) ([]Domain, error) {
	return s.domains(ctx, fmt.Sprintf(`SELECT qname, count(), max(ts), uniqExact(client) FROM %s.dns_log
		WHERE ts >= ? AND ts < ? AND has(answers, ?) GROUP BY qname ORDER BY max(ts) DESC LIMIT %d`, s.db, limit),
		f.From, f.To, v6(a))
}

func (s *Store) domains(ctx context.Context, q string, args ...any) ([]Domain, error) {
	rows, err := s.conn.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Domain{}
	for rows.Next() {
		var d Domain
		if err := rows.Scan(&d.Name, &d.Queries, &d.Last, &d.Clients); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// RecentNames returns the last name per answer address since t, to fill
// the in-memory map after a restart.
func (s *Store) RecentNames(ctx context.Context, since time.Time) (map[netip.Addr]string, error) {
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`SELECT a, argMax(qname, ts) FROM %s.dns_log
		ARRAY JOIN answers AS a WHERE ts >= ? GROUP BY a LIMIT 500000`, s.db), since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[netip.Addr]string{}
	for rows.Next() {
		var a netip.Addr
		var n string
		if err := rows.Scan(&a, &n); err != nil {
			return nil, err
		}
		out[a.Unmap()] = n
	}
	return out, rows.Err()
}
