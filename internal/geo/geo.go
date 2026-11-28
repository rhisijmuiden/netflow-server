// Package geo adds country and network owner (ASN) to IP addresses using the
// free DB-IP Lite databases (CC BY 4.0, "IP Geolocation by DB-IP",
// https://db-ip.com). The databases are downloaded into the state directory
// and refreshed monthly.
package geo

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
)

// Info is what we know about one address.
type Info struct {
	Country string `json:"country,omitempty"` // ISO 3166-1 alpha-2, e.g. "NL"
	ASN     uint32 `json:"asn,omitempty"`
	Org     string `json:"org,omitempty"` // owner of the ASN, e.g. "KPN B.V."
	// Private is set for RFC 1918, CGNAT, loopback, link-local and ULA
	// addresses: they are on your own network and have no country.
	Private bool `json:"private,omitempty"`
}

const (
	countryFile = "dbip-country-lite.mmdb"
	asnFile     = "dbip-asn-lite.mmdb"
	maxAge      = 32 * 24 * time.Hour
)

// BaseURL is where the monthly DB-IP Lite files are published.
var BaseURL = "https://download.db-ip.com/free"

// DB looks addresses up. The zero value and a nil *DB answer only Private.
type DB struct {
	dir string
	log *slog.Logger

	mu      sync.RWMutex
	country *maxminddb.Reader
	asn     *maxminddb.Reader
	loaded  time.Time
}

// Open loads whatever databases are already in dir.
func Open(dir string, log *slog.Logger) *DB {
	d := &DB{dir: dir, log: log}
	if err := d.reload(); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Warn("geoip: load", "err", err)
	}
	return d
}

// Ready reports whether lookups return countries and ASNs.
func (d *DB) Ready() bool {
	if d == nil {
		return false
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.country != nil || d.asn != nil
}

// Lookup never fails: unknown addresses return an empty Info.
func (d *DB) Lookup(a netip.Addr) Info {
	a = a.Unmap()
	if IsPrivate(a) {
		return Info{Private: true}
	}
	var out Info
	if d == nil {
		return out
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.country != nil {
		var rec struct {
			Country struct {
				ISOCode string `maxminddb:"iso_code"`
			} `maxminddb:"country"`
		}
		if d.country.Lookup(a).Decode(&rec) == nil {
			out.Country = rec.Country.ISOCode
		}
	}
	if d.asn != nil {
		var rec struct {
			ASN uint32 `maxminddb:"autonomous_system_number"`
			Org string `maxminddb:"autonomous_system_organization"`
		}
		if d.asn.Lookup(a).Decode(&rec) == nil {
			out.ASN, out.Org = rec.ASN, rec.Org
		}
	}
	return out
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// IsPrivate reports addresses that belong to the local network.
func IsPrivate(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsMulticast() ||
		a.IsUnspecified() || (a.Is4() && cgnat.Contains(a))
}

func (d *DB) reload() error {
	c, errC := maxminddb.Open(filepath.Join(d.dir, countryFile))
	a, errA := maxminddb.Open(filepath.Join(d.dir, asnFile))
	if errC != nil && errA != nil {
		return errors.Join(errC, errA)
	}
	d.mu.Lock()
	oldC, oldA := d.country, d.asn
	if errC == nil {
		d.country = c
	}
	if errA == nil {
		d.asn = a
	}
	d.loaded = time.Now()
	d.mu.Unlock()
	if errC == nil && oldC != nil {
		oldC.Close()
	}
	if errA == nil && oldA != nil {
		oldA.Close()
	}
	return nil
}

// Keep downloads missing or outdated databases now and then once a day.
func (d *DB) Keep(ctx context.Context) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		if err := d.Update(ctx); err != nil {
			d.log.Warn("geoip: update failed, will retry tomorrow", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Update fetches each database that is missing or older than a month.
func (d *DB) Update(ctx context.Context) error {
	if err := os.MkdirAll(d.dir, 0o755); err != nil {
		return err
	}
	changed := false
	var errs []error
	for _, f := range []struct{ file, kind string }{{countryFile, "country"}, {asnFile, "asn"}} {
		path := filepath.Join(d.dir, f.file)
		if st, err := os.Stat(path); err == nil && time.Since(st.ModTime()) < maxAge {
			continue
		}
		if err := d.download(ctx, f.kind, path); err != nil {
			errs = append(errs, err)
			continue
		}
		changed = true
	}
	if changed {
		if err := d.reload(); err != nil {
			errs = append(errs, err)
		} else {
			d.log.Info("geoip: databases loaded", "dir", d.dir)
		}
	}
	return errors.Join(errs...)
}

// download tries this month's file and falls back to last month's, because
// a new month's file appears a day or two after the 1st.
func (d *DB) download(ctx context.Context, kind, dest string) error {
	now := time.Now().UTC()
	var lastErr error
	for _, m := range []time.Time{now, now.AddDate(0, -1, 0)} {
		url := fmt.Sprintf("%s/dbip-%s-lite-%s.mmdb.gz", BaseURL, kind, m.Format("2006-01"))
		if lastErr = fetch(ctx, url, dest); lastErr == nil {
			return nil
		}
	}
	return lastErr
}

func fetch(ctx context.Context, url, dest string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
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
	zr, err := gzip.NewReader(res.Body)
	if err != nil {
		return fmt.Errorf("%s: %w", url, err)
	}
	tmp := dest + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	// The country file is about 8 MB unpacked, the ASN file about 9 MB.
	if _, err := io.Copy(f, io.LimitReader(zr, 512<<20)); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	// Refuse a file that is not a valid database.
	r, err := maxminddb.Open(tmp)
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("%s: %w", url, err)
	}
	r.Close()
	return os.Rename(tmp, dest)
}
