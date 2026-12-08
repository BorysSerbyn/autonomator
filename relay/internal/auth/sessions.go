package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"os"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
)

// SessionLife is how long a session lasts after its last request.
const SessionLife = 30 * 24 * time.Hour

const slideEvery = time.Hour

type session struct {
	User     string    `json:"user"`
	Stamp    string    `json:"stamp"`
	LastUsed time.Time `json:"lastUsed"`
}

// Sessions are the signed-in sessions, kept by their token's hash in sessions.json.
type Sessions struct {
	path  string
	users string
	now   func() time.Time
	mu    sync.Mutex
	byKey map[string]session
}

// OpenSessions reads sessions.json, checking each session's user against
// users.json at users, read again on each check.
func OpenSessions(path, users string) *Sessions {
	s := &Sessions{path: path, users: users, now: time.Now, byKey: map[string]session{}}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &s.byKey)
	}
	return s
}

func key(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Start begins a session for u, returning its token: 256 random bits.
func (s *Sessions) Start(u User) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byKey[key(token)] = session{User: u.Name, Stamp: stamp(u), LastUsed: s.now()}
	s.save()
	return token, nil
}

// Check is the user a token's session is for, while it lasts: 30 days from
// its last request, and until its user's password changes. slid is true when
// its life was extended, for the cookie to be too.
func (s *Sessions) Check(token string) (u User, slid, ok bool) {
	if token == "" {
		return User{}, false, false
	}
	k, now := key(token), s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	got, ok := s.byKey[k]
	if !ok {
		return User{}, false, false
	}
	users, _ := LoadUsers(s.users)
	u, known := users.User(got.User)
	if !known || stamp(u) != got.Stamp || now.Sub(got.LastUsed) > SessionLife {
		delete(s.byKey, k)
		s.save()
		return User{}, false, false
	}
	if now.Sub(got.LastUsed) >= slideEvery {
		got.LastUsed, slid = now, true
		s.byKey[k] = got
		s.save()
	}
	return u, slid, true
}

// End ends a token's session.
func (s *Sessions) End(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byKey, key(token))
	s.save()
}

func (s *Sessions) save() {
	now := s.now()
	maps.DeleteFunc(s.byKey, func(_ string, got session) bool { return now.Sub(got.LastUsed) > SessionLife })
	b, err := json.Marshal(s.byKey)
	if err == nil {
		err = config.WriteFile(s.path, b, 0o600)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("sessions: %v", err)
	}
}
