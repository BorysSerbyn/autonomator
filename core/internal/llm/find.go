package llm

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"
)

// FindCLI is an agent CLI's binary, as look finds it, and the protocol for
// its version (at). When it isn't on PATH it may have been installed since
// the login PATH was saved, so that's saved again (at most once a minute:
// the scheduler asks every pass) and it's looked for again.
func FindCLI[P any](e Env, look func() (string, error), at func(ctx context.Context, path, cacheFile string) (P, error)) (string, P, error) {
	var none P
	path, err := look()
	if err != nil {
		if info, err := os.Stat(e.LoginPath); e.SaveLoginPath != nil && (err != nil || time.Since(info.ModTime()) > time.Minute) {
			_ = e.SaveLoginPath(e.LoginPath)
		}
		if path, err = look(); err != nil {
			return "", none, err
		}
	}
	protocol, err := at(context.Background(), path, e.CLIVersions)
	if err != nil {
		return "", none, err
	}
	return path, protocol, nil
}

// CLIProblem says what's wrong with an agent CLI (name, in words), from
// FindCLI's error: too old, missing (notFound, said as notInstalled), or
// can't be used.
func CLIProblem(name string, err, notFound error, notInstalled string) string {
	var old *TooOldError
	switch {
	case errors.As(err, &old):
		return err.Error()
	case errors.Is(err, notFound):
		return notInstalled
	}
	return name + " can't be used: " + err.Error()
}

// Cache keeps an answer about the agent CLI at a path for a minute: the
// scheduler asks every pass, and each answer runs the CLI.
type Cache struct {
	mu     sync.Mutex
	path   string
	at     time.Time
	answer string
}

// Get is the answer for path, asked again when it's older than a minute,
// or for another path; an error isn't kept.
func (c *Cache) Get(path string, ask func() (string, error)) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.path == path && time.Since(c.at) < time.Minute {
		return c.answer, nil
	}
	answer, err := ask()
	if err != nil {
		return "", err
	}
	c.path, c.at, c.answer = path, time.Now(), answer
	return answer, nil
}

// Forget drops the answer kept.
func (c *Cache) Forget() {
	c.mu.Lock()
	c.path, c.at = "", time.Time{}
	c.mu.Unlock()
}
