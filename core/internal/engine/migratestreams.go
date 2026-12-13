package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"go.yaml.in/yaml/v3"
)

const (
	formerStream     = "watcher"
	formerStreamFile = "stream.yaml"
)

func moveStreamPaths(a *App, _ secrets.Store) error {
	l := a.Layout
	var errs []error
	for from, to := range map[string]string{l.in("watchers"): l.Streams(), l.in("watcher-data"): l.in("stream-data"), l.in("watcher-state.json"): l.StreamState()} {
		errs = append(errs, leftAsIs(move(from, to)))
	}
	return errors.Join(errs...)
}

func move(from, to string) error {
	info, err := os.Lstat(from)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	kept, err := os.Lstat(to)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return os.Rename(from, to)
	case err != nil:
		return err
	case !info.IsDir():
		if info.ModTime().After(kept.ModTime()) {
			return os.Rename(from, to)
		}
		return nil
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if src, dst := filepath.Join(from, e.Name()), filepath.Join(to, e.Name()); !exists(dst) {
			if err := os.Rename(src, dst); err != nil {
				return err
			}
		}
	}
	_ = os.Remove(from)
	return nil
}

func renameStreamFiles(a *App, _ secrets.Store) error {
	return a.keepingUnedited(func() error {
		var errs []error
		for _, dir := range folders(a.Layout.Streams()) {
			if former, now := filepath.Join(dir, formerStream+".yaml"), filepath.Join(dir, streams.DescriptionFile); exists(former) && !exists(now) {
				errs = append(errs, leftAsIs(os.Rename(former, now)))
			}
		}
		return errors.Join(errs...)
	})
}

func renameStreamTrust(a *App, _ secrets.Store) error {
	return editJSON(a.Layout.Trust(), []string{formerStream}, func(v any) bool {
		changed := false
		for _, rec := range items(field(v, "routines")) {
			changed = renamed(rec, formerStream, "stream") || changed
			changed = renamed(field(rec, "trigger"), formerStream, "stream") || changed
		}
		return changed
	})
}

func renameStreamInstalls(a *App, _ secrets.Store) error {
	return editJSON(a.Layout.TemplateInstalls(), []string{formerStream}, func(v any) bool {
		changed := false
		for _, rec := range items(field(v, "installs")) {
			changed = replaced(rec, "kind", formerStream, "stream") || changed
		}
		return changed
	})
}

func renameStreamState(a *App, _ secrets.Store) error {
	return editJSON(a.Layout.StreamState(), []string{formerStream}, func(v any) bool {
		return renamed(v, formerStream+"s", "streams")
	})
}

func renameRedStreams(a *App, _ secrets.Store) error {
	return editJSON(a.Layout.Red(), []string{formerStream + ":"}, func(v any) bool {
		changed := false
		keys, _ := v.([]any)
		for i, k := range keys {
			if s, ok := k.(string); ok && strings.HasPrefix(s, formerStream+":") {
				keys[i], changed = "stream:"+strings.TrimPrefix(s, formerStream+":"), true
			}
		}
		return changed
	})
}

func renameNotificationStreams(a *App, _ secrets.Store) error {
	return editJSON(a.Layout.Notifications(), []string{formerStream}, func(v any) bool {
		changed := false
		for _, n := range items(field(v, "notifications")) {
			changed = renamed(n, formerStream, "stream") || changed
		}
		return changed
	})
}

func renameHistory(a *App, _ secrets.Store) error {
	paths, err := filepath.Glob(filepath.Join(a.Layout.History(), "*", "*.json"))
	if err != nil {
		return err
	}
	var errs []error
	for _, path := range paths {
		errs = append(errs, leftAsIs(editRecord(path, []string{formerStream, formerBackend}, func(v any) bool {
			changed := replaced(field(v, "result"), "backend", formerBackend, "api")
			for _, e := range items(field(v, "events")) {
				changed = renamed(e, formerStream, "stream") || changed
			}
			return changed
		})))
	}
	return errors.Join(errs...)
}

var formerLiveMode = regexp.MustCompile(`(?m)^mode:(\s*)(["']?)stream(["']?)(\s*(?:#.*)?)$`)

func liveStreams(a *App, _ secrets.Store) error {
	var errs []error
	for _, dir := range folders(a.Layout.Streams()) {
		path := filepath.Join(dir, streams.DescriptionFile)
		raw, err := os.ReadFile(path)
		if err != nil || !formerLiveMode.Match(raw) {
			continue
		}
		to := formerLiveMode.ReplaceAll(raw, []byte("mode:${1}${2}live${3}${4}"))
		if err := a.rewrite(filepath.Base(dir), path, raw, to, nil); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("%s: %w", path, err)))
		}
	}
	return errors.Join(errs...)
}

var formerStreamKey = regexp.MustCompile(`(^|[\s{,])` + formerStream + `(\s*):`)

func streamNamed(value string) string {
	return formerStreamKey.ReplaceAllString(value, "${1}stream${2}:")
}

func hookStreams(a *App, _ secrets.Store) error {
	var errs []error
	for _, dir := range folders(a.Layout.in(formerHooks)) {
		path := filepath.Join(dir, formerHookFile)
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		to := editKey(string(raw), "on", streamNamed)
		if to == string(raw) {
			continue
		}
		if err := a.rewrite(filepath.Base(dir), path, raw, []byte(to), nil); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("%s: %w", path, err)))
		}
	}
	return errors.Join(errs...)
}

func moveSecrets(a *App, s secrets.Store) error {
	if s == nil {
		return nil
	}
	moves := map[string]string{formerLocalKey: localKey}
	for _, dir := range folders(a.Layout.Streams()) {
		var declared struct {
			Secrets []struct {
				Name string `yaml:"name"`
			} `yaml:"secrets"`
		}
		raw, err := os.ReadFile(filepath.Join(dir, formerStreamFile))
		if err != nil || yaml.Unmarshal(raw, &declared) != nil {
			continue
		}
		name := filepath.Base(dir)
		for _, sec := range declared.Secrets {
			moves[SecretKey(formerStream, name, sec.Name)] = SecretKey("stream", name, sec.Name)
		}
	}
	var errs []error
	for from, to := range moves {
		errs = append(errs, moveSecret(s, from, to))
	}
	return errors.Join(errs...)
}

func moveSecret(s secrets.Store, from, to string) error {
	v, stored, err := secrets.Lookup(s, from)
	if err != nil || !stored {
		return err
	}
	if _, has, err := secrets.Lookup(s, to); err != nil {
		return err
	} else if !has {
		if err := s.Set(to, v); err != nil {
			return err
		}
	}
	return s.Delete(from)
}
