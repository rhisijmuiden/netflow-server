package store

import (
	"strings"
	"testing"
	"time"
)

func TestFilterWhere(t *testing.T) {
	f := NewFilter(time.Hour)
	if w, a := f.where(); strings.Contains(w, "proto") || len(a) != 2 || f.Narrowed() {
		t.Fatalf("plain: %s %v", w, a)
	}
	p, port := uint8(17), uint16(53)
	f.Proto, f.Port = &p, &port
	w, a := f.where()
	if !strings.Contains(w, "proto = ?") || !strings.Contains(w, "src_port = ? OR dst_port = ?") || len(a) != 5 {
		t.Fatalf("filtered: %s %v", w, a)
	}
	if f.Window() != time.Hour {
		t.Fatal("window")
	}
}

func TestMAC(t *testing.T) {
	for _, in := range []string{"60:a4:4c:54:b8:41", "60-A4-4C-54-B8-41", "60a44c54b841"} {
		m, ok := ParseMAC(in)
		if !ok || FormatMAC(m) != "60:a4:4c:54:b8:41" {
			t.Fatalf("%s -> %x %v", in, m, ok)
		}
	}
	if _, ok := ParseMAC("60:a4:4c"); ok {
		t.Fatal("short MAC accepted")
	}
}
