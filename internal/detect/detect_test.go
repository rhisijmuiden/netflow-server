package detect

import (
	"github.com/rhisijmuiden/netflow-server/internal/store"
	"testing"
	"time"
)

func TestMeasureRegular(t *testing.T) {
	var starts []int64
	base := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC).UnixMilli()
	for i := 0; i < 60; i++ {
		jitter := int64((i%3 - 1) * 500) // ±0.5 s
		starts = append(starts, base+int64(i)*60_000+jitter)
	}
	// A flow split in two must not count as a gap.
	starts = append(starts[:10], append([]int64{starts[9] + 200}, starts[10:]...)...)
	r := Measure(starts)
	if r.N < 50 || r.Mean < 59 || r.Mean > 61 || r.CV > 0.05 {
		t.Fatalf("regular series: %+v", r)
	}
}

func TestMeasureIrregular(t *testing.T) {
	base := int64(1_700_000_000_000)
	gaps := []int64{5, 300, 12, 900, 45, 2, 600, 30, 240, 7, 1200, 60, 3, 400}
	starts := []int64{base}
	for _, g := range gaps {
		base += g * 1000
		starts = append(starts, base)
	}
	if r := Measure(starts); r.CV < 0.5 {
		t.Fatalf("irregular series looks regular: %+v", r)
	}
	if r := Measure([]int64{base}); r.N != 0 {
		t.Fatalf("single start: %+v", r)
	}
}

func TestSpike(t *testing.T) {
	hist := make([]float64, 0, 100)
	for i := 0; i < 100; i++ {
		hist = append(hist, float64(50e6+(i%7)*5e6))
	}
	if ok, _, _ := Spike(hist, 60e6); ok {
		t.Fatal("normal hour flagged")
	}
	if ok, med, _ := Spike(hist, 2e9); !ok || med < 50e6 {
		t.Fatalf("2 GB hour not flagged (median %v)", med)
	}
	if ok, _, _ := Spike(hist[:10], 2e9); ok {
		t.Fatal("too little history must never flag")
	}
}

func TestFresh(t *testing.T) {
	e := New(nil, nil, nil, Settings{}, nil)
	now := time.Now()
	if !e.fresh("k", time.Hour, now) {
		t.Fatal("first time must be fresh")
	}
	if e.fresh("k", time.Hour, now.Add(30*time.Minute)) {
		t.Fatal("within quiet period")
	}
	if !e.fresh("k", time.Hour, now.Add(2*time.Hour)) {
		t.Fatal("after quiet period")
	}
}

func TestCapInfo(t *testing.T) {
	var in []store.Alert
	for i := 0; i < 10; i++ {
		in = append(in, store.Alert{Severity: "info"}, store.Alert{Severity: "warning"})
	}
	out := capInfo(in, 3)
	if len(out) != 13 {
		t.Fatalf("got %d", len(out))
	}
}
