// Package unifi reads client and device names from a UniFi console (UDM,
// UDM-Pro, UDM Beast, Cloud Key) through the official UniFi Network
// Integration API, so local addresses show "Reinder's laptop" instead of
// 10.10.20.15. Create the API key in UniFi Network under Settings >
// Control Plane > Integrations.
package unifi

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Settings are stored in <state_dir>/unifi.json (mode 0600).
type Settings struct {
	Enabled    bool   `json:"enabled"`
	URL        string `json:"url"` // https://10.10.4.254
	APIKey     string `json:"api_key,omitempty"`
	SkipVerify bool   `json:"skip_verify"` // consoles use a self-signed certificate
}

// Name is what UniFi knows about an address or MAC.
type Name struct {
	Name string `json:"name"`
	MAC  string `json:"mac,omitempty"`
	Kind string `json:"kind,omitempty"` // WIRED, WIRELESS, VPN, device
}

// Status of the last sync.
type Status struct {
	At      time.Time `json:"at"`
	OK      bool      `json:"ok"`
	Error   string    `json:"error,omitempty"`
	Clients int       `json:"clients"`
	Devices int       `json:"devices"`
	Sites   int       `json:"sites"`
}

// Directory keeps the names and refreshes them.
type Directory struct {
	path string
	log  *slog.Logger

	mu     sync.RWMutex
	set    Settings
	byIP   map[netip.Addr]Name
	byMAC  map[string]Name
	status Status
	kick   chan struct{}
}

// Open loads the settings.
func Open(stateDir string, log *slog.Logger) (*Directory, error) {
	d := &Directory{path: filepath.Join(stateDir, "unifi.json"), log: log, set: Settings{SkipVerify: true},
		byIP: map[netip.Addr]Name{}, byMAC: map[string]Name{}, kick: make(chan struct{}, 1)}
	data, err := os.ReadFile(d.path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &d.set); err != nil {
			return nil, fmt.Errorf("parse %s: %w", d.path, err)
		}
	case !os.IsNotExist(err):
		return nil, err
	}
	return d, nil
}

// Settings returns the current settings.
func (d *Directory) Settings() Settings {
	if d == nil {
		return Settings{}
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.set
}

// Status returns the result of the last sync.
func (d *Directory) Status() Status {
	if d == nil {
		return Status{}
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.status
}

// Validate checks settings before saving.
func (s Settings) Validate() error {
	if !s.Enabled {
		return nil
	}
	u, err := url.Parse(s.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("the console address must look like https://192.168.1.1")
	}
	if s.APIKey == "" {
		return errors.New("an API key is required")
	}
	return nil
}

// Save stores settings and syncs right away.
func (d *Directory) Save(s Settings) error {
	s.URL = strings.TrimRight(strings.TrimSpace(s.URL), "/")
	if err := s.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := d.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, d.path); err != nil {
		return err
	}
	d.mu.Lock()
	d.set = s
	if !s.Enabled {
		d.byIP, d.byMAC, d.status = map[netip.Addr]Name{}, map[string]Name{}, Status{}
	}
	d.mu.Unlock()
	select {
	case d.kick <- struct{}{}:
	default:
	}
	return nil
}

// ByIP returns the UniFi name of a local address.
func (d *Directory) ByIP(a netip.Addr) (Name, bool) {
	if d == nil {
		return Name{}, false
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	n, ok := d.byIP[a.Unmap()]
	return n, ok
}

// ByMAC returns the UniFi name of a MAC address (aa:bb:cc:dd:ee:ff).
func (d *Directory) ByMAC(mac string) (Name, bool) {
	if d == nil {
		return Name{}, false
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	n, ok := d.byMAC[strings.ToLower(mac)]
	return n, ok
}

// Keep syncs every 5 minutes and right after the settings change.
func (d *Directory) Keep(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		if s := d.Settings(); s.Enabled {
			st := d.Sync(ctx, s)
			if !st.OK {
				d.log.Warn("unifi: sync failed", "err", st.Error)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-d.kick:
		}
	}
}

// Sync fetches all clients and devices of all sites with the given
// settings. It is also used by the Test button with unsaved settings; only
// a sync with the saved settings updates the directory.
func (d *Directory) Sync(ctx context.Context, s Settings) Status {
	st := Status{At: time.Now().UTC()}
	byIP, byMAC, err := fetchAll(ctx, s, &st)
	if err != nil {
		st.Error = err.Error()
	} else {
		st.OK = true
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if s == d.set {
		d.status = st
		if err == nil {
			d.byIP, d.byMAC = byIP, byMAC
		}
	}
	return st
}

type page[T any] struct {
	Offset     int `json:"offset"`
	Limit      int `json:"limit"`
	Count      int `json:"count"`
	TotalCount int `json:"totalCount"`
	Data       []T `json:"data"`
}

type site struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type client struct {
	Type       string `json:"type"`
	Name       string `json:"name"`
	IPAddress  string `json:"ipAddress"`
	MACAddress string `json:"macAddress"`
}

type device struct {
	Name       string `json:"name"`
	Model      string `json:"model"`
	IPAddress  string `json:"ipAddress"`
	MACAddress string `json:"macAddress"`
}

func fetchAll(ctx context.Context, s Settings, st *Status) (map[netip.Addr]Name, map[string]Name, error) {
	hc := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: s.SkipVerify}, //nolint:gosec // consoles ship a self-signed certificate
	}}
	base := strings.TrimRight(s.URL, "/") + "/proxy/network/integration/v1"
	sites, err := list[site](ctx, hc, s.APIKey, base+"/sites")
	if err != nil {
		return nil, nil, err
	}
	st.Sites = len(sites)
	byIP := map[netip.Addr]Name{}
	byMAC := map[string]Name{}
	add := func(ip, mac string, n Name) {
		if n.Name == "" {
			return
		}
		mac = strings.ToLower(mac)
		n.MAC = mac
		if a, err := netip.ParseAddr(ip); err == nil {
			byIP[a.Unmap()] = n
		}
		if mac != "" {
			byMAC[mac] = n
		}
	}
	for _, si := range sites {
		devs, err := list[device](ctx, hc, s.APIKey, base+"/sites/"+url.PathEscape(si.ID)+"/devices")
		if err != nil {
			return nil, nil, err
		}
		for _, dv := range devs {
			add(dv.IPAddress, dv.MACAddress, Name{Name: dv.Name, Kind: "device"})
		}
		st.Devices += len(devs)
		cls, err := list[client](ctx, hc, s.APIKey, base+"/sites/"+url.PathEscape(si.ID)+"/clients")
		if err != nil {
			return nil, nil, err
		}
		for _, c := range cls {
			add(c.IPAddress, c.MACAddress, Name{Name: c.Name, Kind: c.Type})
		}
		st.Clients += len(cls)
	}
	return byIP, byMAC, nil
}

// list follows offset paging until everything is read.
func list[T any](ctx context.Context, hc *http.Client, key, u string) ([]T, error) {
	var out []T
	for offset := 0; offset < 100000; {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s?offset=%d&limit=200", u, offset), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("X-API-KEY", key)
		req.Header.Set("Accept", "application/json")
		res, err := hc.Do(req)
		if err != nil {
			return nil, err
		}
		var p page[T]
		err = json.NewDecoder(res.Body).Decode(&p)
		res.Body.Close()
		switch {
		case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
			return nil, fmt.Errorf("UniFi refused the API key (%s)", res.Status)
		case res.StatusCode == http.StatusNotFound:
			return nil, errors.New("no Integration API at this address (UniFi Network 9.0 or newer is needed)")
		case res.StatusCode != http.StatusOK:
			return nil, fmt.Errorf("UniFi answered %s", res.Status)
		case err != nil:
			return nil, fmt.Errorf("unexpected answer from UniFi: %w", err)
		}
		out = append(out, p.Data...)
		offset += len(p.Data)
		if len(p.Data) == 0 || offset >= p.TotalCount {
			break
		}
	}
	return out, nil
}
