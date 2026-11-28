package api

import (
	"net/http/httptest"
	"testing"
)

func TestFilterParams(t *testing.T) {
	f, ok := filter(httptest.NewRequest("GET", "/api/overview?range=1h&proto=UDP&port=53", nil))
	if !ok || f.Proto == nil || *f.Proto != 17 || f.Port == nil || *f.Port != 53 {
		t.Fatalf("named proto: %+v %v", f, ok)
	}
	if f, ok := filter(httptest.NewRequest("GET", "/api/overview?proto=6", nil)); !ok || *f.Proto != 6 || f.Port != nil {
		t.Fatal("numeric proto")
	}
	for _, bad := range []string{"proto=foo", "proto=300", "port=70000", "port=abc"} {
		if _, ok := filter(httptest.NewRequest("GET", "/api/overview?"+bad, nil)); ok {
			t.Fatalf("%s should be rejected", bad)
		}
	}
}
