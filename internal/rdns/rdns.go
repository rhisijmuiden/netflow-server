// Package rdns resolves IP addresses to host names (PTR records) with a
// cache, so the UI can show names next to addresses without slowing down.
package rdns

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	ttl        = 6 * time.Hour
	negTTL     = 30 * time.Minute
	maxEntries = 100_000
	parallel   = 16
)

type entry struct {
	name    string
	expires time.Time
	pending bool
}

// Cache looks up and remembers PTR names.
type Cache struct {
	lookup func(ctx context.Context, addr string) ([]string, error)
	sem    chan struct{}

	mu      sync.Mutex
	entries map[netip.Addr]*entry
	now     func() time.Time
}

// New uses the system resolver, which on a UniFi network also knows the
// DHCP host names of local devices.
func New() *Cache {
	r := &net.Resolver{}
	return &Cache{
		lookup:  r.LookupAddr,
		sem:     make(chan struct{}, parallel),
		entries: map[netip.Addr]*entry{},
		now:     time.Now,
	}
}

// Names returns the names that are known, waiting at most wait for new
// lookups. Lookups that take longer finish in the background, so the next
// call has them.
func (c *Cache) Names(addrs []netip.Addr, wait time.Duration) map[netip.Addr]string {
	if c == nil {
		return nil
	}
	out := map[netip.Addr]string{}
	var wg sync.WaitGroup
	var mu sync.Mutex
	now := c.now()
	for _, a := range addrs {
		a = a.Unmap()
		c.mu.Lock()
		e := c.entries[a]
		if e != nil && (e.pending || now.Before(e.expires)) {
			if e.name != "" {
				out[a] = e.name
			}
			c.mu.Unlock()
			continue
		}
		if len(c.entries) >= maxEntries {
			c.pruneLocked(now)
		}
		c.entries[a] = &entry{pending: true, name: nameOf(e)}
		c.mu.Unlock()

		wg.Add(1)
		go func(a netip.Addr) {
			defer wg.Done()
			name := c.resolve(a)
			if name != "" {
				mu.Lock()
				out[a] = name
				mu.Unlock()
			}
		}(a)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(wait):
	}
	mu.Lock()
	defer mu.Unlock()
	res := make(map[netip.Addr]string, len(out))
	for k, v := range out {
		res[k] = v
	}
	return res
}

func nameOf(e *entry) string {
	if e == nil {
		return ""
	}
	return e.name
}

func (c *Cache) resolve(a netip.Addr) string {
	c.sem <- struct{}{}
	defer func() { <-c.sem }()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	names, err := c.lookup(ctx, a.String())
	name := ""
	if err == nil && len(names) > 0 {
		name = strings.TrimSuffix(names[0], ".")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	exp := ttl
	if name == "" {
		exp = negTTL
	}
	c.entries[a] = &entry{name: name, expires: c.now().Add(exp)}
	return name
}

func (c *Cache) pruneLocked(now time.Time) {
	for k, e := range c.entries {
		if !e.pending && now.After(e.expires) {
			delete(c.entries, k)
		}
	}
	if len(c.entries) >= maxEntries {
		c.entries = map[netip.Addr]*entry{}
	}
}
