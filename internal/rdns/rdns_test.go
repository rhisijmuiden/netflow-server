package rdns

import (
	"context"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

func TestNamesCacheAndBackground(t *testing.T) {
	var calls atomic.Int32
	c := New()
	c.lookup = func(ctx context.Context, addr string) ([]string, error) {
		calls.Add(1)
		switch addr {
		case "1.1.1.1":
			return []string{"one.one.one.one."}, nil
		case "9.9.9.9":
			time.Sleep(200 * time.Millisecond)
			return []string{"dns9.quad9.net."}, nil
		}
		return nil, errors.New("nxdomain")
	}
	a, slow, none := netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("9.9.9.9"), netip.MustParseAddr("192.0.2.1")
	got := c.Names([]netip.Addr{a, slow, none}, 50*time.Millisecond)
	if got[a] != "one.one.one.one" {
		t.Fatalf("fast name: %v", got)
	}
	if _, ok := got[slow]; ok {
		t.Fatal("slow lookup should not be waited for")
	}
	time.Sleep(300 * time.Millisecond)
	got = c.Names([]netip.Addr{a, slow, none}, 50*time.Millisecond)
	if got[slow] != "dns9.quad9.net" || len(got) != 2 {
		t.Fatalf("second call: %v", got)
	}
	if calls.Load() != 3 {
		t.Fatalf("cached names must not be looked up again, calls=%d", calls.Load())
	}
}
