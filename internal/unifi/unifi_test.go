package unifi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"testing"
)

func TestSync(t *testing.T) {
	clients := []client{}
	for i := 0; i < 250; i++ {
		clients = append(clients, client{Type: "WIRELESS", Name: "phone-" + strconv.Itoa(i), IPAddress: "10.0.1." + strconv.Itoa(i%250), MACAddress: "AA:BB:CC:00:00:" + strconv.Itoa(10+i%80)})
	}
	clients[0] = client{Type: "WIRED", Name: "nas", IPAddress: "10.0.0.5", MACAddress: "AA:BB:CC:DD:EE:01"}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-KEY") != "k" {
			w.WriteHeader(401)
			return
		}
		off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		var data any
		total := 1
		switch r.URL.Path {
		case "/proxy/network/integration/v1/sites":
			data = []site{{ID: "s1", Name: "Default"}}
		case "/proxy/network/integration/v1/sites/s1/devices":
			data = []device{{Name: "UDM Beast", IPAddress: "10.0.0.1", MACAddress: "68:D7:9A:55:20:0E"}}
		case "/proxy/network/integration/v1/sites/s1/clients":
			end := off + 200
			if end > len(clients) {
				end = len(clients)
			}
			data, total = clients[off:end], len(clients)
		default:
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"offset": off, "totalCount": total, "data": data})
	}))
	defer srv.Close()

	d, err := Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	s := Settings{Enabled: true, URL: srv.URL, APIKey: "k", SkipVerify: true}
	if err := d.Save(s); err != nil {
		t.Fatal(err)
	}
	st := d.Sync(context.Background(), d.Settings())
	if !st.OK || st.Clients != 250 || st.Devices != 1 {
		t.Fatalf("status %+v", st)
	}
	if n, ok := d.ByIP(netip.MustParseAddr("::ffff:10.0.0.5")); !ok || n.Name != "nas" {
		t.Fatalf("by ip: %+v", n)
	}
	if n, ok := d.ByMAC("68:d7:9a:55:20:0e"); !ok || n.Name != "UDM Beast" {
		t.Fatalf("by mac: %+v", n)
	}
	bad := s
	bad.APIKey = "wrong"
	if st := d.Sync(context.Background(), bad); st.OK {
		t.Fatal("wrong key accepted")
	}
	if _, ok := d.ByIP(netip.MustParseAddr("10.0.0.5")); !ok {
		t.Fatal("a test with other settings must not clear the names")
	}
	if (Settings{Enabled: true, URL: "10.0.0.1", APIKey: "k"}).Validate() == nil {
		t.Fatal("URL without scheme accepted")
	}
}
