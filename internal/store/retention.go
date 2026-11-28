package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Retention says how long each kind of data is kept, in days. It is edited
// in the UI and stored in <state_dir>/retention.json; until then
// clickhouse.retention_days from config.yaml sets the raw flows.
type Retention struct {
	FlowsDays  int `json:"flows_days"`  // every flow record
	HourlyDays int `json:"hourly_days"` // hourly totals per address pair and service
	MinuteDays int `json:"minute_days"` // per-minute totals for the overview graph
	AlertsDays int `json:"alerts_days"`
	AuditDays  int `json:"audit_days"`
}

// DefaultRetention for a new installation.
func DefaultRetention(flowsDays int) Retention {
	return Retention{FlowsDays: flowsDays, HourlyDays: 90, MinuteDays: 365, AlertsDays: 400, AuditDays: 400}
}

// Validate keeps the values sensible.
func (r Retention) Validate() error {
	check := func(name string, v, lo, hi int) error {
		if v < lo || v > hi {
			return fmt.Errorf("%s must be between %d and %d days", name, lo, hi)
		}
		return nil
	}
	return errors.Join(
		check("raw flows", r.FlowsDays, 1, 730),
		check("hourly totals", r.HourlyDays, 1, 1830),
		check("minute totals", r.MinuteDays, 1, 1830),
		check("alerts", r.AlertsDays, 7, 1830),
		check("audit log", r.AuditDays, 30, 3650),
	)
}

func loadRetention(stateDir string, flowsDays int) (Retention, string) {
	path := filepath.Join(stateDir, "retention.json")
	r := DefaultRetention(flowsDays)
	if data, err := os.ReadFile(path); err == nil {
		var saved Retention
		if json.Unmarshal(data, &saved) == nil && saved.Validate() == nil {
			r = saved
		}
	}
	return r, path
}

// Retention returns the current settings.
func (s *Store) Retention() Retention {
	s.retMu.Lock()
	defer s.retMu.Unlock()
	return s.ret
}

// SetRetention applies new retention to the tables and saves it.
func (s *Store) SetRetention(ctx context.Context, r Retention) error {
	if err := r.Validate(); err != nil {
		return err
	}
	if err := s.applyRetention(ctx, r); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(r, "", "  ")
	tmp := s.retPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.retPath); err != nil {
		return err
	}
	s.retMu.Lock()
	s.ret = r
	s.retMu.Unlock()
	return nil
}

func (s *Store) applyRetention(ctx context.Context, r Retention) error {
	for _, q := range []string{
		fmt.Sprintf("ALTER TABLE %s.flows MODIFY TTL toDateTime(received) + INTERVAL %d DAY", s.db, r.FlowsDays),
		fmt.Sprintf("ALTER TABLE %s.dns_log MODIFY TTL toDateTime(ts) + INTERVAL %d DAY", s.db, r.FlowsDays),
		fmt.Sprintf("ALTER TABLE %s.traffic_1h MODIFY TTL hour + INTERVAL %d DAY", s.db, r.HourlyDays),
		fmt.Sprintf("ALTER TABLE %s.traffic_1m MODIFY TTL minute + INTERVAL %d DAY", s.db, r.MinuteDays),
		fmt.Sprintf("ALTER TABLE %s.alerts MODIFY TTL toDateTime(ts) + INTERVAL %d DAY", s.db, r.AlertsDays),
		fmt.Sprintf("ALTER TABLE %s.audit MODIFY TTL toDateTime(ts) + INTERVAL %d DAY", s.db, r.AuditDays),
	} {
		if err := s.conn.Exec(ctx, q); err != nil {
			return fmt.Errorf("retention: %w", err)
		}
	}
	return nil
}

// migrateHourly creates the hourly totals per address pair and service.
// They keep "who talked to whom" long after the raw flows are gone.
func (s *Store) migrateHourly(ctx context.Context) error {
	for _, q := range []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.traffic_1h (
			hour     DateTime('UTC'),
			src_addr IPv6,
			dst_addr IPv6,
			proto    UInt8,
			port     UInt16,
			bytes    UInt64,
			packets  UInt64,
			flows    UInt64
		) ENGINE = SummingMergeTree
		PARTITION BY toYYYYMM(hour)
		ORDER BY (hour, src_addr, dst_addr, proto, port)
		TTL hour + INTERVAL 90 DAY`, s.db),
		fmt.Sprintf(`CREATE MATERIALIZED VIEW IF NOT EXISTS %s.traffic_1h_mv TO %s.traffic_1h AS
			SELECT toStartOfHour(received) AS hour, src_addr, dst_addr, proto,
			       least(src_port, dst_port) AS port,
			       sum(bytes * sampling_rate) AS bytes,
			       sum(packets * sampling_rate) AS packets,
			       count() AS flows
			FROM %s.flows GROUP BY hour, src_addr, dst_addr, proto, port`, s.db, s.db, s.db),
	} {
		if err := s.conn.Exec(ctx, q); err != nil {
			return fmt.Errorf("migrate hourly: %w", err)
		}
	}
	return nil
}

// TableUsage is the size of one table on disk.
type TableUsage struct {
	Table  string    `json:"table"`
	Rows   uint64    `json:"rows"`
	Bytes  uint64    `json:"bytes"`
	Oldest time.Time `json:"oldest"`
}

// DiskUsage is the ClickHouse data disk.
type DiskUsage struct {
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
}

// Usage returns the size of every table and the free disk space.
func (s *Store) Usage(ctx context.Context) ([]TableUsage, DiskUsage, error) {
	rows, err := s.conn.Query(ctx, `SELECT table, sum(rows), sum(bytes_on_disk), min(min_time)
		FROM system.parts WHERE database = ? AND active GROUP BY table ORDER BY sum(bytes_on_disk) DESC`, s.db)
	if err != nil {
		return nil, DiskUsage{}, err
	}
	defer rows.Close()
	out := []TableUsage{}
	for rows.Next() {
		var u TableUsage
		if err := rows.Scan(&u.Table, &u.Rows, &u.Bytes, &u.Oldest); err != nil {
			return nil, DiskUsage{}, err
		}
		out = append(out, u)
	}
	var d DiskUsage
	if err := s.conn.QueryRow(ctx, `SELECT free_space, total_space FROM system.disks WHERE name = 'default'`).Scan(&d.Free, &d.Total); err != nil {
		return out, d, err
	}
	return out, d, rows.Err()
}
