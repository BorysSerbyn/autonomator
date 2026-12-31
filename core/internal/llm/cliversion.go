package llm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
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

type TooOldError struct {
	CLI        string
	Have, Need Version
	Update     string
}

func (e *TooOldError) Error() string {
	return fmt.Sprintf("%s %s is too old: this app needs %s or later, so update it with %s", e.CLI, e.Have, e.Need, e.Update)
}

type InstalledCLI struct {
	Path, Stamp string
	Version     Version
	Unread      string
	ReadAt      time.Time
}

const cliVersionStands = time.Hour

func (is *InstalledCLI) StillStands(now time.Time) bool {
	return is != nil && is.Unread == "" && now.Sub(is.ReadAt) < cliVersionStands
}

func (is *InstalledCLI) Missing() bool { return is != nil && is.Path == "" }

func (is *InstalledCLI) couldBeRead() error {
	if is.Unread != "" {
		return errors.New(is.Unread)
	}
	return nil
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
	return func() { runVersion = saved }
}

func installedAt(ctx context.Context, path string, known *InstalledCLI) (*InstalledCLI, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	stamp := fmt.Sprint(info.ModTime().UnixNano(), info.Size())
	if known != nil && known.Path == path && known.Stamp == stamp {
		return known, known.couldBeRead()
	}
	is := &InstalledCLI{Path: path, Stamp: stamp, ReadAt: time.Now()}
	out, err := runVersion(ctx, path)
	if err == nil {
		is.Version, err = ParseVersion(string(out))
	}
	if err != nil {
		is.Unread = fmt.Sprintf("%s --version: %v", filepath.Base(path), err)
	}
	return is, is.couldBeRead()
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
