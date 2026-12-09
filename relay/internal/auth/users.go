package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
)

const MinPassword = 12

const Admin = "admin"

type User struct {
	Name string `json:"name"`
	Role string `json:"role"`
	Hash string `json:"hash"`
}

type Users struct {
	Users []User `json:"users"`
}

var ErrNoUsers = errors.New("no admin yet: run `autono-relay setup`")

func LoadUsers(path string) (Users, error) {
	var u Users
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return u, fmt.Errorf("no %s, so %w", path, ErrNoUsers)
	}
	if err != nil {
		return u, err
	}
	if err := json.Unmarshal(b, &u); err != nil {
		return u, fmt.Errorf("%s: %w", path, err)
	}
	return u, nil
}

func (u Users) Save(path string) error {
	b, err := json.MarshalIndent(u, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFile(path, append(b, '\n'), 0o640)
}

func (u *Users) SetPassword(name, role, password string) error {
	if len(password) < MinPassword {
		return fmt.Errorf("the password must have at least %d characters", MinPassword)
	}
	h, err := hash(password)
	if err != nil {
		return err
	}
	for i := range u.Users {
		if u.Users[i].Name == name {
			u.Users[i].Hash = h
			return nil
		}
	}
	u.Users = append(u.Users, User{Name: name, Role: role, Hash: h})
	return nil
}

func (u Users) Admin() (User, bool) {
	for _, user := range u.Users {
		if user.Role == Admin {
			return user, true
		}
	}
	return User{}, false
}

type Argon2 struct {
	Time, Memory uint32
	Threads      uint8
}

var Cost = Argon2{Time: 3, Memory: 64 * 1024, Threads: 4}

var b64 = base64.RawStdEncoding

func hash(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	c := Cost
	key := argon2.IDKey([]byte(password), salt, c.Time, c.Memory, c.Threads, 32)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, c.Memory, c.Time, c.Threads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

func matches(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false
	}
	var memory, t uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &t, &threads); err != nil || t < 1 || threads < 1 {
		return false
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, t, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func (u Users) User(name string) (User, bool) {
	for _, user := range u.Users {
		if user.Name == name {
			return user, true
		}
	}
	return User{}, false
}

var dummy = sync.OnceValue(func() string { h, _ := hash("not a password of anyone's"); return h })

func (u Users) SignIn(name, password string) (User, bool) {
	user, ok := u.User(name)
	if !ok {
		matches(dummy(), password)
		return User{}, false
	}
	return user, matches(user.Hash, password)
}

func stamp(u User) string {
	sum := sha256.Sum256([]byte(u.Hash))
	return base64.RawURLEncoding.EncodeToString(sum[:12])
}
