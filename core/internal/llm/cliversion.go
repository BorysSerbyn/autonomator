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

// Version is a dotted version, like 2.1.331.
type Version []int

var versionRE = regexp.MustCompile(`\d+(\.\d+)+`)

// ParseVersion reads the first dotted version in s (`claude --version`
// prints "2.1.331 (Claude Code)", `codex --version` "codex-cli 0.171.0").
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

// MustVersion is ParseVersion for the versions implementations are tagged with.
func MustVersion(s string) Version {
	v, err := ParseVersion(s)
	if err != nil {
		panic(err)
	}
	return v
}

// Less says v is older than w (missing parts count as 0).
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

// Versioned is an implementation of an agent CLI's protocol, for versions
// from Since up to the next implementation's.
type Versioned interface{ Since() Version }

// Protocols are an agent CLI's protocol implementations, oldest first, one
// per version that changed something the backend relies on; CLI is its name
// in words, Update how to update it.
type Protocols[P Versioned] struct {
	CLI, Update string
	Impls       []P
}

// Newest is the newest implementation.
func (ps Protocols[P]) Newest() P { return ps.Impls[len(ps.Impls)-1] }

// Oldest is the oldest implementation: older versions don't run.
func (ps Protocols[P]) Oldest() P { return ps.Impls[0] }

// For is the newest implementation whose Since is v or older (TooOldError
// when none is).
func (ps Protocols[P]) For(v Version) (p P, err error) {
	for i := len(ps.Impls) - 1; i >= 0; i-- {
		if !v.Less(ps.Impls[i].Since()) {
			return ps.Impls[i], nil
		}
	}
	return p, &TooOldError{CLI: ps.CLI, Have: v, Need: ps.Oldest().Since(), Update: ps.Update}
}

// At is For the CLI at path's version (InstalledVersion).
func (ps Protocols[P]) At(ctx context.Context, path, cacheFile string) (p P, err error) {
	v, err := InstalledVersion(ctx, path, cacheFile)
	if err != nil {
		return p, err
	}
	return ps.For(v)
}

// TooOldError is an agent CLI older than every implementation of its protocol.
type TooOldError struct {
	CLI        string // its name, as I know it ("Claude Code", "Codex")
	Have, Need Version
	Update     string // how to update it
}

func (e *TooOldError) Error() string {
	return fmt.Sprintf("%s %s is too old: this app needs %s or later (update it with %s)", e.CLI, e.Have, e.Need, e.Update)
}

// An agent CLI's version is kept, by binary, in memory and in a file (the
// cacheFile InstalledVersion is given) so short-lived commands share it:
// the scheduler asks on every pass, CLI commands and the setup window on
// each run. It's asked again when the binary changes (an update replaces
// it), after an hour (a version manager's shim doesn't change when what it
// runs does), and a failure is kept for a minute (a CLI that hangs on
// --version mustn't hold up every pass).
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

// runVersion runs `<path> --version`, with nothing on its standard input.
// Tests replace it (SetVersionForTests): they never run an agent CLI.
var runVersion = func(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, path, "--version").Output() // stdin: /dev/null
}

// SetVersionForTests makes every agent CLI report version(name) (name is
// its binary's, e.g. "claude" or "codex"), or fail with its error, without
// running it; it returns the function that undoes it.
func SetVersionForTests(version func(name string) (string, error)) (undo func()) {
	saved := runVersion
	runVersion = func(_ context.Context, path string) ([]byte, error) {
		base := filepath.Base(path) // claude, claude.exe, claude.cmd
		v, err := version(strings.TrimSuffix(base, filepath.Ext(base)))
		return []byte(v), err
	}
	forgetVersions()
	return func() {
		runVersion = saved
		forgetVersions()
	}
}

// InstalledVersion is the version of the agent CLI at path, kept in
// cacheFile ("" keeps it in memory only).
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
			return nil, err // cancelled: not the binary's answer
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

// writeVersionCache records path's entry; a failure only costs a --version
// next time.
func writeVersionCache(file, path string, c cachedVersion) {
	_ = atomicfile.UpdateJSON(file, func(p string) (map[string]cachedVersion, error) {
		return readVersionCache(p), nil
	}, func(m map[string]cachedVersion) error {
		m[path] = c
		return nil
	})
}

// RunCLI runs the agent CLI (name, its command) at path with args, returning
// what it printed; a failure says which command and what it printed.
func RunCLI(ctx context.Context, name, path string, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%s %s: %v: %s", name, strings.Join(args[:min(2, len(args))], " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

// ModelID is a routine's model (<provider>/<id>) as an agent CLI on provider
// takes it: the id, a name without a provider as is; ok is false for
// another provider's.
func ModelID(name, provider string) (id string, ok bool) {
	p, id, qualified := strings.Cut(name, "/")
	if !qualified {
		return name, true
	}
	return id, p == provider
}
