package intel

import (
	"io"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsersAndLookup(t *testing.T) {
	dir := t.TempDir()
	write := func(id, body string) {
		if err := os.WriteFile(filepath.Join(dir, id+".txt"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("feodo", "# Feodo\n# comment\n203.0.113.7\n10.0.0.5\n")
	write("threatfox", "# \"first_seen_utc\",\"ioc_id\",\"ioc_value\"\n\"2026-11-28 10:00:00\", \"123\", \"198.51.100.9:443\", \"botnet_cc\"\n")
	write("spamhaus-drop", `{"cidr":"192.0.2.0/24","sblid":"SBL1"}`+"\n"+`{"type":"metadata","timestamp":1}`+"\n")
	write("et-compromised", "0.0.0.0/0\n")

	d := Open(dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	check := func(ip string, want ...string) {
		t.Helper()
		var got []string
		for _, m := range d.Lookup(netip.MustParseAddr(ip)) {
			got = append(got, m.FeedID)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s: got %v want %v", ip, got, want)
		}
	}
	check("203.0.113.7", "feodo")
	check("::ffff:198.51.100.9", "threatfox")
	check("192.0.2.200", "spamhaus-drop")
	check("10.0.0.5") // private addresses are never flagged
	check("8.8.8.8")  // /0 is ignored
	for _, s := range d.Statuses() {
		if s.ID == "feodo" && s.Entries != 1 {
			t.Fatalf("feodo entries %d", s.Entries)
		}
	}
}
