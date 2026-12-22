package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

var (
	formerSettingKey  = regexp.MustCompile(`^(` + formerRoutines + `|` + formerHooks + `)\.([^.]+)\.(.+)$`)
	formerSettingLine = regexp.MustCompile(`(?m)^[ \t]*["']?(?:` + formerRoutines + `|` + formerHooks + `)\.[^.\s"']+\.`)
)

func automationsOwnState(a *App, _ secrets.Store) error {
	l := a.Layout
	former, err := l.formerSettings()
	if err == nil && len(former) == 0 {
		return nil
	}
	if a.graph != nil {
		return leftAsIs(errWaitsForStart)
	}
	if err != nil {
		return leftAsIs(err)
	}
	var left []error
	var moved []string
	for _, name := range slices.Sorted(maps.Keys(former)) {
		f := former[name]
		var err error
		if len(f.chosen) > 0 {
			err = giveState(l, name, "settings", func(had map[string]string) map[string]string {
				maps.Copy(f.chosen, had)
				return f.chosen
			})
		}
		if errors.As(err, new(leftItem)) {
			left = append(left, err)
			continue
		}
		if err != nil {
			return err
		}
		moved = append(moved, f.keys...)
		for _, key := range f.unused {
			logf("%s was set for another trigger than %s has, so it's dropped", key, name)
		}
	}
	return errors.Join(append(left, leftAsIs(dropSettings(l.Config(), func(key string) bool { return slices.Contains(moved, key) })))...)
}

type formerlySet struct {
	chosen       map[string]string
	keys, unused []string
}

func (l Layout) formerSettings() (map[string]*formerlySet, error) {
	saved, err := (settings.Store{Path: l.Config()}).Saved()
	if raw, _ := os.ReadFile(l.Config()); err != nil && !formerSettingLine.Match(raw) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("the settings of each automation, which the config file has: %w", err)
	}
	sections := map[string][]string{}
	for _, key := range slices.Sorted(maps.Keys(saved)) {
		if m := formerSettingKey.FindStringSubmatch(key); m != nil && names.Valid(m[2]) {
			sections[m[2]] = append(sections[m[2]], m[1])
		}
	}
	out := map[string]*formerlySet{}
	for name, has := range sections {
		used := l.sectionOf(name)
		if used == "" && !slices.Contains(has, formerRoutines) {
			used = formerHooks
		} else if used == "" {
			used = formerRoutines
		}
		f := &formerlySet{chosen: map[string]string{}}
		for _, key := range slices.Sorted(maps.Keys(saved)) {
			m := formerSettingKey.FindStringSubmatch(key)
			if m == nil || m[2] != name {
				continue
			}
			text, writable := settingText(saved[key])
			switch {
			case m[1] != used:
				f.unused = append(f.unused, key)
			case !writable:
				continue
			default:
				f.chosen[m[3]] = text
			}
			f.keys = append(f.keys, key)
		}
		if len(f.keys) > 0 {
			out[name] = f
		}
	}
	return out, nil
}

func settingText(v any) (text string, writable bool) {
	switch v := v.(type) {
	case nil, map[string]any:
		return "", false
	case []any:
		items := make([]string, len(v))
		for i, item := range v {
			s, ok := item.(string)
			if !ok || s == "" || strings.Contains(s, ",") {
				return "", false
			}
			items[i] = s
		}
		return strings.Join(items, ","), true
	}
	return settings.Setting{}.Text(v), true
}

func giveState[T any](l Layout, name, field string, now func(had T) T) error {
	path := l.StateOf(Hooks.key(name))
	entry, err := atomicfile.ReadStates(path)
	if err != nil {
		return leftAsIs(fmt.Errorf("%s: %w", path, err))
	}
	had, err := atomicfile.Load[T](entry, field)
	if err != nil {
		return leftAsIs(fmt.Errorf("%s: %w", path, err))
	}
	if entry[field], err = json.Marshal(now(had)); err != nil {
		return err
	}
	return atomicfile.WriteJSON(path, entry)
}

func (l Layout) sectionOf(name string) string {
	if d, err := l.parsed(name); err == nil {
		return d.Section()
	}
	switch rec := l.trustedAs(name); {
	case rec == nil:
		return ""
	case rec.Trigger != nil:
		return formerHooks
	}
	return formerRoutines
}

func (l Layout) parsed(name string) (automations.Definition, error) {
	path := automations.Path(l.Automations(), name)
	raw, err := os.ReadFile(path)
	if err != nil {
		return automations.Definition{}, err
	}
	src, _ := withoutEnabled(string(raw))
	return automations.Parse(name, path, src)
}

func (l Layout) trustedAs(name string) *trust.Record {
	entry, _ := atomicfile.ReadStates(l.StateOf(Hooks.key(name)))
	rec, _ := atomicfile.Load[*trust.Record](entry, "trust")
	return rec
}
