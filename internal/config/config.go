// Package config loads the Netflow Server configuration file.
package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is the on-disk configuration (/etc/netflow-server/config.yaml).
type Config struct {
	// Channel is the update channel: "production" (branch main) or "test" (branch test).
	Channel string `yaml:"channel"`

	// StateDir holds runtime state such as the admin password hash.
	StateDir string `yaml:"state_dir"`

	Collector struct {
		// Listen is the UDP address for NetFlow v5/v9 and IPFIX, e.g. ":2055".
		Listen string `yaml:"listen"`
		// Workers decode packets in parallel.
		Workers int `yaml:"workers"`
	} `yaml:"collector"`

	HTTP struct {
		Listen string `yaml:"listen"`
		// AdminUser / AdminPassword are the first login. After the first login the
		// UI asks for a new password, which is stored in StateDir and replaces this one.
		AdminUser     string `yaml:"admin_user"`
		AdminPassword string `yaml:"admin_password"`
	} `yaml:"http"`

	ClickHouse struct {
		Addr     string `yaml:"addr"`
		Database string `yaml:"database"`
		Username string `yaml:"username"`
		Password string `yaml:"password"`
		// RetentionDays is how long raw flows are kept.
		RetentionDays int `yaml:"retention_days"`
	} `yaml:"clickhouse"`

	GeoIP struct {
		// Enabled downloads the free DB-IP Lite databases (country and ASN)
		// into StateDir/geoip and refreshes them monthly.
		Enabled bool `yaml:"enabled"`
		// HomeCountry is where this network is (ISO code, e.g. "NL"); the world
		// map draws connection lines from there.
		HomeCountry string `yaml:"home_country"`
	} `yaml:"geoip"`

	Alerts struct {
		// Enabled runs the detectors (scans, beaconing, first seen, uploads).
		Enabled bool `yaml:"enabled"`
		// ThreatIntel downloads public malware/C2 blocklists into
		// StateDir/intel (abuse.ch, Spamhaus DROP, Emerging Threats).
		ThreatIntel bool `yaml:"threat_intel"`
		// LearningDays: no "first seen" alerts in the first days after install.
		LearningDays  int `yaml:"learning_days"`
		PortScanPorts int `yaml:"port_scan_ports"`
		HostScanHosts int `yaml:"host_scan_hosts"`
	} `yaml:"alerts"`

	// FlushInterval controls how often batches are written to ClickHouse.
	FlushInterval time.Duration `yaml:"flush_interval"`
	// BatchSize is the maximum number of flows per insert.
	BatchSize int `yaml:"batch_size"`
}

// Default returns a configuration with sane defaults.
func Default() Config {
	var c Config
	c.Channel = "production"
	c.StateDir = "/var/lib/netflow-server"
	c.GeoIP.Enabled = true
	c.Alerts.Enabled = true
	c.Alerts.ThreatIntel = true
	c.Alerts.LearningDays = 7
	c.Collector.Listen = ":2055"
	c.Collector.Workers = 4
	c.HTTP.Listen = ":8080"
	c.HTTP.AdminUser = "admin"
	c.ClickHouse.Addr = "127.0.0.1:9000"
	c.ClickHouse.Database = "netflow"
	c.ClickHouse.Username = "default"
	c.ClickHouse.RetentionDays = 30
	c.FlushInterval = 2 * time.Second
	c.BatchSize = 5000
	return c
}

// Load reads path on top of the defaults. A missing file is not an error.
func Load(path string) (Config, error) {
	c := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return c, nil
		}
		return c, err
	}
	if err := yaml.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("parse %s: %w", path, err)
	}
	if c.Channel != "production" && c.Channel != "test" {
		return c, fmt.Errorf("channel must be production or test, got %q", c.Channel)
	}
	if c.ClickHouse.RetentionDays <= 0 {
		c.ClickHouse.RetentionDays = 30
	}
	if c.Collector.Workers <= 0 {
		c.Collector.Workers = 1
	}
	if c.BatchSize <= 0 {
		c.BatchSize = 5000
	}
	if c.FlushInterval <= 0 {
		c.FlushInterval = 2 * time.Second
	}
	return c, nil
}
