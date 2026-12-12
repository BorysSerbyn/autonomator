package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type migration func(a *App, s secrets.Store) error

var migrations = []migration{
	moveStreamPaths,
	renameStreamInstalls,
	renameStreamFiles,
	renameStreamTrust,
	renameStreamState,
	renameRedStreams,
	renameNotificationStreams,
	renameHistory,
	migrateSettings,
	migratePrompts,
	liveStreams,
	hookStreams,
	runningScripts,
	moveSecrets,
	trustInstallations,
	originKeys,
	installKinds,
	oneRunList,
}

func Migrate(configPath string, s secrets.Store) error { return LayoutOf(configPath).migrate(s) }

func (l Layout) Migrated() string { return l.in("migrated") }

func (l Layout) migrate(s secrets.Store) error {
	if _, err := os.Stat(l.Data()); err != nil || migratedUpTo(l) >= len(migrations) {
		return nil
	}
	unlock, err := filelock.Lock(filepath.Join(l.Locks(), "migrate.lock"), true)
	if err != nil {
		return err
	}
	defer unlock()
	from := migratedUpTo(l)
	if from >= len(migrations) {
		return nil
	}
	a := &App{Layout: l}
	var errs []error
	for _, m := range migrations[from:] {
		errs = append(errs, m(a, s))
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return atomicfile.Write(l.Migrated(), []byte(strconv.Itoa(len(migrations))))
}

func migratedUpTo(l Layout) int {
	b, err := os.ReadFile(l.Migrated())
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

func (a *App) keepingUnedited(change func() error) error {
	f, err := a.installStore().Load()
	if err != nil {
		return err
	}
	unedited := map[string]installs.Record{}
	for name, rec := range f.Installs {
		if h, err := a.installedHash(name); err == nil && h == rec.Installed {
			unedited[name] = rec
		}
	}
	changed := change()
	return errors.Join(changed, a.installStore().Change(func(f *installs.File) error {
		for name, rec := range unedited {
			if h, err := a.installedHash(name); err == nil {
				rec.Installed = h
				f.Installs[name] = rec
			}
		}
		return nil
	}))
}

func (a *App) rewrite(s *Store, name, path string, to []byte, asItWas func(trust.Approval) trust.Approval) error {
	if err := trustInstallations(a, nil); err != nil {
		return err
	}
	return a.keepingUnedited(func() error {
		if err := atomicfile.Write(path, to); err != nil {
			return err
		}
		found := s.named(a.Layout, name)
		if len(found) == 0 {
			return nil
		}
		now, err := found[0].approval(a)
		if err != nil {
			return nil
		}
		rec, ok, err := a.trustedRecord(name)
		if err != nil || !ok || !rec.Equal(asItWas(now)) {
			return err
		}
		return a.trustStore().Trust(map[string]trust.Approval{name: now}, time.Now())
	})
}

func describedBy(former []byte) func(trust.Approval) trust.Approval {
	sum := programs.ChecksumText(string(former))
	return func(ap trust.Approval) trust.Approval {
		if ap.Program != nil {
			p := *ap.Program
			p.Description, ap.Program = sum, &p
		}
		if ap.Stream != nil {
			p := *ap.Stream
			p.Description, ap.Stream = sum, &p
		}
		if ap.ExternalApp != nil {
			d := *ap.ExternalApp
			d.Description, ap.ExternalApp = sum, &d
		}
		return ap
	}
}

func folders(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func editJSON(path string, needles []string, edit func(v any) bool) error {
	return atomicfile.Locked(path, func() error {
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !containsAny(raw, needles) {
			return err
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		var v any
		if d.Decode(&v) != nil || !edit(v) {
			return nil
		}
		return atomicfile.WriteJSON(path, v)
	})
}

func containsAny(raw []byte, needles []string) bool {
	for _, n := range needles {
		if bytes.Contains(raw, []byte(n)) {
			return true
		}
	}
	return false
}

func field(v any, key string) any {
	m, _ := v.(map[string]any)
	return m[key]
}

func items(v any) []any {
	switch v := v.(type) {
	case []any:
		return v
	case map[string]any:
		out := make([]any, 0, len(v))
		for _, x := range v {
			out = append(out, x)
		}
		return out
	}
	return nil
}

func renamed(v any, from, to string) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	was, ok := m[from]
	if !ok {
		return false
	}
	if now, has := m[to]; !has || now == "" || now == nil {
		m[to] = was
	}
	delete(m, from)
	return true
}

func replaced(v any, key, from, to string) bool {
	m, ok := v.(map[string]any)
	if !ok || m[key] != from {
		return false
	}
	m[key] = to
	return true
}

func editKey(text, key string, edit func(value string) string) string {
	lines := strings.SplitAfter(text, "\n")
	for i, line := range lines {
		rest, ok := strings.CutPrefix(line, key+":")
		if !ok {
			continue
		}
		j := i + 1
		for j < len(lines) && (strings.TrimSpace(lines[j]) == "" || strings.HasPrefix(lines[j], " ") || strings.HasPrefix(lines[j], "\t")) {
			j++
		}
		value := rest + strings.Join(lines[i+1:j], "")
		return strings.Join(lines[:i], "") + key + ":" + edit(value) + strings.Join(lines[j:], "")
	}
	return text
}
