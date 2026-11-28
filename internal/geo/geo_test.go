package geo

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
)

func build(t *testing.T, typ string, rec mmdbtype.Map) []byte {
	t.Helper()
	tree, err := mmdbwriter.New(mmdbwriter.Options{DatabaseType: typ, RecordSize: 24})
	if err != nil {
		t.Fatal(err)
	}
	_, n, _ := net.ParseCIDR("1.1.1.0/24")
	if err := tree.Insert(n, rec); err != nil {
		t.Fatal(err)
	}
	var raw, gz bytes.Buffer
	if _, err := tree.WriteTo(&raw); err != nil {
		t.Fatal(err)
	}
	w := gzip.NewWriter(&gz)
	w.Write(raw.Bytes())
	w.Close()
	return gz.Bytes()
}

func TestDownloadAndLookup(t *testing.T) {
	country := build(t, "DBIP-Country-Lite", mmdbtype.Map{"country": mmdbtype.Map{"iso_code": mmdbtype.String("AU")}})
	asn := build(t, "DBIP-ASN-Lite", mmdbtype.Map{
		"autonomous_system_number":       mmdbtype.Uint32(13335),
		"autonomous_system_organization": mmdbtype.String("Cloudflare, Inc."),
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "-country-"):
			w.Write(country)
		case strings.Contains(r.URL.Path, "-asn-"):
			w.Write(asn)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	BaseURL = srv.URL

	d := Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if d.Ready() {
		t.Fatal("empty dir should not be ready")
	}
	if err := d.Update(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := d.Lookup(netip.MustParseAddr("::ffff:1.1.1.1"))
	if got.Country != "AU" || got.ASN != 13335 || got.Org != "Cloudflare, Inc." {
		t.Fatalf("lookup: %+v", got)
	}
	if !d.Lookup(netip.MustParseAddr("10.10.4.20")).Private || !d.Lookup(netip.MustParseAddr("100.64.1.1")).Private {
		t.Fatal("private ranges")
	}
	if got := d.Lookup(netip.MustParseAddr("9.9.9.9")); got.Country != "" || got.Private {
		t.Fatalf("unknown: %+v", got)
	}
	var nilDB *DB
	if !nilDB.Lookup(netip.MustParseAddr("192.168.1.1")).Private {
		t.Fatal("nil DB must still detect private")
	}
}
