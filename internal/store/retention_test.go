package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRetention(t *testing.T) {
	if err := DefaultRetention(30).Validate(); err != nil {
		t.Fatal(err)
	}
	bad := DefaultRetention(30)
	bad.FlowsDays = 0
	if bad.Validate() == nil {
		t.Fatal("0 days accepted")
	}
	dir := t.TempDir()
	if r, _ := loadRetention(dir, 14); r.FlowsDays != 14 {
		t.Fatalf("default from config: %+v", r)
	}
	_ = os.WriteFile(filepath.Join(dir, "retention.json"), []byte(`{"flows_days":60,"hourly_days":365,"minute_days":365,"alerts_days":400,"audit_days":400}`), 0o600)
	if r, _ := loadRetention(dir, 14); r.FlowsDays != 60 || r.HourlyDays != 365 {
		t.Fatalf("saved file ignored: %+v", r)
	}
}
