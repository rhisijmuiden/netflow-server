// Package store writes flows to ClickHouse and answers the analysis queries
// behind the dashboard and the IP lookup.
package store

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/rhisijmuiden/netflow-server/internal/collector"
	"github.com/rhisijmuiden/netflow-server/internal/config"
)

// Store is a ClickHouse-backed flow store.
type Store struct {
	conn    driver.Conn
	db      string
	log     *slog.Logger
	written atomic.Uint64
	failed  atomic.Uint64

	retMu   sync.Mutex
	ret     Retention
	retPath string
}

// Open connects to ClickHouse and creates the schema when needed.
func Open(ctx context.Context, cfg config.Config, log *slog.Logger) (*Store, error) {
	conn, err := clickhouse.Open(&clickhouse.Options{
		Addr: []string{cfg.ClickHouse.Addr},
		Auth: clickhouse.Auth{
			Database: "default",
			Username: cfg.ClickHouse.Username,
			Password: cfg.ClickHouse.Password,
		},
		DialTimeout: 5 * time.Second,
		Compression: &clickhouse.Compression{Method: clickhouse.CompressionLZ4},
	})
	if err != nil {
		return nil, err
	}
	if err := conn.Ping(ctx); err != nil {
		return nil, fmt.Errorf("clickhouse ping %s: %w", cfg.ClickHouse.Addr, err)
	}
	s := &Store{conn: conn, db: cfg.ClickHouse.Database, log: log}
	s.ret, s.retPath = loadRetention(cfg.StateDir, cfg.ClickHouse.RetentionDays)
	if err := s.migrate(ctx, s.ret.FlowsDays); err != nil {
		return nil, err
	}
	if err := s.applyRetention(ctx, s.ret); err != nil {
		return nil, err
	}
	return s, nil
}

// Close closes the connection.
func (s *Store) Close() error { return s.conn.Close() }

// Stats returns how many flows were written and how many failed.
func (s *Store) Stats() (written, failed uint64) { return s.written.Load(), s.failed.Load() }

func (s *Store) migrate(ctx context.Context, retentionDays int) error {
	stmts := []string{
		fmt.Sprintf("CREATE DATABASE IF NOT EXISTS %s", s.db),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.flows (
			received      DateTime64(3, 'UTC'),
			flow_start    DateTime64(3, 'UTC'),
			flow_end      DateTime64(3, 'UTC'),
			exporter      IPv6,
			version       UInt16,
			sampling_rate UInt64,
			src_addr      IPv6,
			dst_addr      IPv6,
			src_port      UInt16,
			dst_port      UInt16,
			proto         UInt8,
			tcp_flags     UInt8,
			bytes         UInt64,
			packets       UInt64,
			in_if         UInt32,
			out_if        UInt32,
			src_mac       UInt64,
			dst_mac       UInt64,
			vlan          UInt16,
			INDEX idx_src src_addr TYPE bloom_filter GRANULARITY 4,
			INDEX idx_dst dst_addr TYPE bloom_filter GRANULARITY 4
		) ENGINE = MergeTree
		PARTITION BY toYYYYMMDD(received)
		ORDER BY (received, exporter)
		TTL toDateTime(received) + INTERVAL %d DAY`, s.db, retentionDays),
		// Keep the TTL in step with the configured retention.
		fmt.Sprintf("ALTER TABLE %s.flows MODIFY TTL toDateTime(received) + INTERVAL %d DAY", s.db, retentionDays),
		// Per-minute totals for the overview graph, kept for one year.
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.traffic_1m (
			minute   DateTime('UTC'),
			exporter IPv6,
			bytes    UInt64,
			packets  UInt64,
			flows    UInt64
		) ENGINE = SummingMergeTree
		PARTITION BY toYYYYMM(minute)
		ORDER BY (minute, exporter)
		TTL minute + INTERVAL 365 DAY`, s.db),
		fmt.Sprintf(`CREATE MATERIALIZED VIEW IF NOT EXISTS %s.traffic_1m_mv TO %s.traffic_1m AS
			SELECT toStartOfMinute(received) AS minute, exporter,
			       sum(bytes * sampling_rate) AS bytes,
			       sum(packets * sampling_rate) AS packets,
			       count() AS flows
			FROM %s.flows GROUP BY minute, exporter`, s.db, s.db, s.db),
	}
	for _, q := range stmts {
		if err := s.conn.Exec(ctx, q); err != nil {
			return fmt.Errorf("migrate: %w\n%s", err, q)
		}
	}
	if err := s.migrateAlerts(ctx); err != nil {
		return err
	}
	if err := s.migrateAudit(ctx); err != nil {
		return err
	}
	if err := s.migrateHourly(ctx); err != nil {
		return err
	}
	return s.migrateDNS(ctx)
}

func v6(a netip.Addr) netip.Addr {
	if !a.IsValid() {
		return netip.IPv6Unspecified()
	}
	if a.Is4() {
		return netip.AddrFrom16(a.As16())
	}
	return a
}

// Writer batches flows from in and inserts them until in is closed.
func (s *Store) Writer(ctx context.Context, in <-chan collector.Flow, batchSize int, every time.Duration) {
	batch := make([]collector.Flow, 0, batchSize)
	tick := time.NewTicker(every)
	defer tick.Stop()
	flush := func() {
		if len(batch) == 0 {
			return
		}
		if err := s.insert(context.Background(), batch); err != nil {
			s.failed.Add(uint64(len(batch)))
			s.log.Error("insert flows", "n", len(batch), "err", err)
		} else {
			s.written.Add(uint64(len(batch)))
		}
		batch = batch[:0]
	}
	for {
		select {
		case f, ok := <-in:
			if !ok {
				flush()
				return
			}
			batch = append(batch, f)
			if len(batch) >= batchSize {
				flush()
			}
		case <-tick.C:
			flush()
		case <-ctx.Done():
			flush()
			return
		}
	}
}

func (s *Store) insert(ctx context.Context, flows []collector.Flow) error {
	b, err := s.conn.PrepareBatch(ctx, fmt.Sprintf("INSERT INTO %s.flows", s.db))
	if err != nil {
		return err
	}
	for _, f := range flows {
		if err := b.Append(
			f.Received, f.Start, f.End, v6(f.Exporter), f.Version, f.SamplingRate,
			v6(f.SrcAddr), v6(f.DstAddr), f.SrcPort, f.DstPort, f.Proto, f.TCPFlags,
			f.Bytes, f.Packets, f.InIf, f.OutIf, f.SrcMAC, f.DstMAC, f.VLAN,
		); err != nil {
			return err
		}
	}
	return b.Send()
}

// ParseRange turns "1h", "24h", "7d" or "30d" into a duration.
func ParseRange(r string) time.Duration {
	switch strings.ToLower(r) {
	case "1h":
		return time.Hour
	case "7d":
		return 7 * 24 * time.Hour
	case "30d":
		return 30 * 24 * time.Hour
	default:
		return 24 * time.Hour
	}
}
