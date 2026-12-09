package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

type Version []int

var versionRE = regexp.MustCompile(`\d+(\.\d+)+`)

func ParseVersion(s string) (Version, error) {
	m := versionRE.FindString(s)
	if m == "" {
		return nil, fmt.Errorf("no version in %q", strings.TrimSpace(s))
	}
	var v Version
	for _, part := range strings.Split(m, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, err
		}
		v = append(v, n)
	}
	return v, nil
}

func MustVersion(s string) Version {
	v, err := ParseVersion(s)
	if err != nil {
		panic(err)
	}
	return v
}

func (v Version) Less(w Version) bool {
	for i := 0; i < len(v) || i < len(w); i++ {
		a, b := 0, 0
		if i < len(v) {
			a = v[i]
		}
		if i < len(w) {
			b = w[i]
		}
		if a != b {
			return a < b
		}
	}
	return false
}

func (v Version) String() string {
	parts := make([]string, len(v))
	for i, n := range v {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ".")
}

type Versioned interface{ Since() Version }

type Protocols[P Versioned] struct {
	CLI, Update string
	Impls       []P
}

func (ps Protocols[P]) Newest() P { return ps.Impls[len(ps.Impls)-1] }

func (ps Protocols[P]) Oldest() P { return ps.Impls[0] }

func (ps Protocols[P]) For(v Version) (p P, err error) {
	for i := len(ps.Impls) - 1; i >= 0; i-- {
		if !v.Less(ps.Impls[i].Since()) {
			return ps.Impls[i], nil
		}
	}
	return p, &TooOldError{CLI: ps.CLI, Have: v, Need: ps.Oldest().Since(), Update: ps.Update}
}

func (ps Protocols[P]) At(ctx context.Context, path, cacheFile string) (p P, err error) {
	v, err := InstalledVersion(ctx, path, cacheFile)
	if err != nil {
		return p, err
	}
	return ps.For(v)
}

type TooOldError struct {
	CLI        string
	Have, Need Version
	Update     string
}

func (e *TooOldError) Error() string {
	return fmt.Sprintf("%s %s is too old: this app needs %s or later (update it with %s)", e.CLI, e.Have, e.Need, e.Update)
}

const (
	versionTTL      = time.Hour
	versionErrorTTL = time.Minute
)

type cachedVersion struct {
	Stamp   string    `json:"stamp"`
	Version string    `json:"version,omitempty"`
	Error   string    `json:"error,omitempty"`
	At      time.Time `json:"at"`
}

func (c cachedVersion) fresh(stamp string, now time.Time) bool {
	ttl := versionTTL
	if c.Error != "" {
		ttl = versionErrorTTL
	}
	return c.Stamp == stamp && !c.At.After(now) && now.Sub(c.At) < ttl
}

func (c cachedVersion) result() (Version, error) {
	if c.Error != "" {
		return nil, errors.New(c.Error)
	}
	return ParseVersion(c.Version)
}

var cliVersions = struct {
	sync.Mutex
	m map[string]cachedVersion
}{m: map[string]cachedVersion{}}

func forgetVersions() {
	cliVersions.Lock()
	cliVersions.m = map[string]cachedVersion{}
	cliVersions.Unlock()
}

var runVersion = func(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, path, "--version").Output()
}

func SetVersionForTests(version func(name string) (string, error)) (undo func()) {
	saved := runVersion
	runVersion = func(_ context.Context, path string) ([]byte, error) {
		base := filepath.Base(path)
		v, err := version(strings.TrimSuffix(base, filepath.Ext(base)))
		return []byte(v), err
	}
	forgetVersions()
	return func() {
		runVersion = saved
		forgetVersions()
	}
}

func InstalledVersion(ctx context.Context, path, cacheFile string) (Version, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	stamp := fmt.Sprint(info.ModTime().UnixNano(), info.Size())
	now := time.Now()
	cliVersions.Lock()
	c, ok := cliVersions.m[path]
	cliVersions.Unlock()
	if !ok && cacheFile != "" {
		c, ok = readVersionCache(cacheFile)[path]
	}
	if ok && c.fresh(stamp, now) {
		return c.result()
	}
	c = cachedVersion{Stamp: stamp, At: now}
	out, err := runVersion(ctx, path)
	var v Version
	if err == nil {
		v, err = ParseVersion(string(out))
	}
	if err != nil {
		err = fmt.Errorf("%s --version: %w", filepath.Base(path), err)
		if ctx.Err() != nil {
			return nil, err
		}
		c.Error = err.Error()
	} else {
		c.Version = v.String()
	}
	cliVersions.Lock()
	cliVersions.m[path] = c
	cliVersions.Unlock()
	if cacheFile != "" {
		writeVersionCache(cacheFile, path, c)
	}
	return v, err
}

func readVersionCache(file string) map[string]cachedVersion {
	m := map[string]cachedVersion{}
	if b, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func writeVersionCache(file, path string, c cachedVersion) {
	_ = atomicfile.UpdateJSON(file, func(p string) (map[string]cachedVersion, error) {
		return readVersionCache(p), nil
	}, func(m map[string]cachedVersion) error {
		m[path] = c
		return nil
	})
}

func RunCLI(ctx context.Context, name, path string, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%s %s: %v: %s", name, strings.Join(args[:min(2, len(args))], " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

func ModelID(name, provider string) (id string, ok bool) {
	p, id, qualified := strings.Cut(name, "/")
	if !qualified {
		return name, true
	}
	return id, p == provider
}
