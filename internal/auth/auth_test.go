package auth

import (
	"errors"
	"testing"
	"time"
)

func TestBootstrapLoginForcesChange(t *testing.T) {
	m, err := New(t.TempDir(), "admin", "bootstrap-pass")
	if err != nil {
		t.Fatal(err)
	}
	tok, s, err := m.Login("1.2.3.4", "admin", "bootstrap-pass")
	if err != nil || !s.MustChange {
		t.Fatalf("login: %v, must_change=%v", err, s != nil && s.MustChange)
	}
	if err := m.ChangePassword(tok, "bootstrap-pass", "short"); !errors.Is(err, ErrTooShort) {
		t.Fatalf("short password: %v", err)
	}
	if err := m.ChangePassword(tok, "wrong", "a-long-new-password"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("wrong current: %v", err)
	}
	if err := m.ChangePassword(tok, "bootstrap-pass", "a-long-new-password"); err != nil {
		t.Fatal(err)
	}
	if s, ok := m.Check(tok); !ok || s.MustChange {
		t.Fatal("session should stay valid and no longer need a change")
	}
	if _, _, err := m.Login("1.2.3.4", "admin", "bootstrap-pass"); !errors.Is(err, ErrInvalid) {
		t.Fatal("bootstrap password must stop working after a change")
	}
}

func TestPasswordPersists(t *testing.T) {
	dir := t.TempDir()
	m, _ := New(dir, "admin", "bootstrap-pass")
	tok, _, _ := m.Login("c", "admin", "bootstrap-pass")
	if err := m.ChangePassword(tok, "bootstrap-pass", "persisted-password"); err != nil {
		t.Fatal(err)
	}
	m2, err := New(dir, "admin", "bootstrap-pass")
	if err != nil {
		t.Fatal(err)
	}
	_, s, err := m2.Login("c", "admin", "persisted-password")
	if err != nil || s.MustChange {
		t.Fatalf("login after restart: %v", err)
	}
}

func TestLockoutAndExpiry(t *testing.T) {
	m, _ := New(t.TempDir(), "admin", "bootstrap-pass")
	now := time.Now()
	m.now = func() time.Time { return now }
	for i := 0; i < maxFailures; i++ {
		m.Login("5.5.5.5", "admin", "nope")
	}
	if _, _, err := m.Login("5.5.5.5", "admin", "bootstrap-pass"); !errors.Is(err, ErrLocked) {
		t.Fatalf("expected lockout, got %v", err)
	}
	if _, _, err := m.Login("6.6.6.6", "admin", "bootstrap-pass"); err != nil {
		t.Fatal("other clients must not be locked out")
	}
	now = now.Add(lockout)
	tok, _, err := m.Login("5.5.5.5", "admin", "bootstrap-pass")
	if err != nil {
		t.Fatalf("lockout should expire: %v", err)
	}
	now = now.Add(SessionTTL + time.Second)
	if _, ok := m.Check(tok); ok {
		t.Fatal("session should expire")
	}
}
