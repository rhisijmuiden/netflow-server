// Package auth handles the admin login: password storage, sessions and
// protection against password guessing.
//
// Until the admin sets a password in the UI, the bootstrap password from
// config.yaml is accepted and the session is flagged MustChange, so the
// login page asks for a new password right away. The new password is stored
// as a bcrypt hash in <state_dir>/auth.json and from then on the config
// password is ignored.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	// SessionTTL is how long a session stays valid without activity.
	SessionTTL = 12 * time.Hour
	// MinPasswordLen is the minimum length of a new password.
	MinPasswordLen = 10

	maxFailures = 5
	lockout     = 5 * time.Minute
)

var (
	ErrInvalid  = errors.New("invalid username or password")
	ErrLocked   = errors.New("too many failed attempts, try again later")
	ErrTooShort = fmt.Errorf("password must be at least %d characters", MinPasswordLen)
)

// Session is a logged-in user.
type Session struct {
	User       string    `json:"user"`
	MustChange bool      `json:"must_change"`
	expires    time.Time `json:"-"`
}

type stored struct {
	Username  string    `json:"username"`
	Hash      string    `json:"hash"`
	ChangedAt time.Time `json:"changed_at"`
}

type failure struct {
	count int
	last  time.Time
}

// Manager keeps the credentials, sessions and failed-login counters.
type Manager struct {
	path          string
	bootstrapUser string
	bootstrapPass string

	mu       sync.Mutex
	cred     *stored
	sessions map[string]*Session
	failures map[string]*failure
	now      func() time.Time
}

// New loads <stateDir>/auth.json if it exists.
func New(stateDir, bootstrapUser, bootstrapPass string) (*Manager, error) {
	m := &Manager{
		path:          filepath.Join(stateDir, "auth.json"),
		bootstrapUser: bootstrapUser,
		bootstrapPass: bootstrapPass,
		sessions:      map[string]*Session{},
		failures:      map[string]*failure{},
		now:           time.Now,
	}
	data, err := os.ReadFile(m.path)
	switch {
	case err == nil:
		var s stored
		if err := json.Unmarshal(data, &s); err != nil {
			return nil, fmt.Errorf("parse %s: %w", m.path, err)
		}
		m.cred = &s
	case !os.IsNotExist(err):
		return nil, err
	}
	return m, nil
}

// Enabled reports whether a password is configured at all. Without one the
// UI is open, which is only meant for development.
func (m *Manager) Enabled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cred != nil || m.bootstrapPass != ""
}

// Login checks the credentials for client (an IP address) and returns a
// session token.
func (m *Manager) Login(client, user, pass string) (string, *Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if f := m.failures[client]; f != nil && f.count >= maxFailures && now.Sub(f.last) < lockout {
		return "", nil, ErrLocked
	}

	mustChange := false
	ok := false
	if m.cred != nil {
		ok = subtle.ConstantTimeCompare([]byte(user), []byte(m.cred.Username)) == 1 &&
			bcrypt.CompareHashAndPassword([]byte(m.cred.Hash), []byte(pass)) == nil
	} else if m.bootstrapPass != "" {
		ok = subtle.ConstantTimeCompare([]byte(user), []byte(m.bootstrapUser)) == 1 &&
			subtle.ConstantTimeCompare([]byte(pass), []byte(m.bootstrapPass)) == 1
		mustChange = true
	}
	if !ok {
		f := m.failures[client]
		if f == nil || now.Sub(f.last) >= lockout {
			f = &failure{}
			m.failures[client] = f
		}
		f.count++
		f.last = now
		return "", nil, ErrInvalid
	}
	delete(m.failures, client)

	token, err := newToken()
	if err != nil {
		return "", nil, err
	}
	s := &Session{User: user, MustChange: mustChange, expires: now.Add(SessionTTL)}
	m.sessions[token] = s
	m.gcLocked(now)
	return token, s, nil
}

// Check returns the session for token and extends it.
func (m *Manager) Check(token string) (*Session, bool) {
	if token == "" {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	s, ok := m.sessions[token]
	if !ok || now.After(s.expires) {
		delete(m.sessions, token)
		return nil, false
	}
	s.expires = now.Add(SessionTTL)
	cp := *s
	return &cp, true
}

// Logout ends a session.
func (m *Manager) Logout(token string) {
	m.mu.Lock()
	delete(m.sessions, token)
	m.mu.Unlock()
}

// ChangePassword sets a new password after checking the current one. All
// other sessions are ended; the session for token stays valid.
func (m *Manager) ChangePassword(token, current, next string) error {
	if len([]rune(next)) < MinPasswordLen {
		return ErrTooShort
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[token]
	if !ok {
		return ErrInvalid
	}
	if m.cred != nil {
		if bcrypt.CompareHashAndPassword([]byte(m.cred.Hash), []byte(current)) != nil {
			return ErrInvalid
		}
	} else if subtle.ConstantTimeCompare([]byte(current), []byte(m.bootstrapPass)) != 1 {
		return ErrInvalid
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(next), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	cred := &stored{Username: s.User, Hash: string(hash), ChangedAt: m.now().UTC()}
	if err := m.save(cred); err != nil {
		return err
	}
	m.cred = cred
	for t := range m.sessions {
		if t != token {
			delete(m.sessions, t)
		}
	}
	s.MustChange = false
	return nil
}

func (m *Manager) save(c *stored) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return err
	}
	tmp := m.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.path)
}

func (m *Manager) gcLocked(now time.Time) {
	for t, s := range m.sessions {
		if now.After(s.expires) {
			delete(m.sessions, t)
		}
	}
	for c, f := range m.failures {
		if now.Sub(f.last) >= lockout {
			delete(m.failures, c)
		}
	}
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
