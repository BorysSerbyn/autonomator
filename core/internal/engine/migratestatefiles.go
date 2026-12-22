package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

var (
	formerEnabledKey      = regexp.MustCompile(`^(routines|hooks|streams)\.([^.]+)\.enabled$`)
	formerEnabledLine     = regexp.MustCompile(`(?m)^[ \t]*["']?((?:routines|hooks|streams)\.[^.\s"']+\.enabled)["']?[ \t]*:[ \t]*([^\s#]*).*(?:\n|$)`)
	formerEnabledInPrompt = regexp.MustCompile(`(?m)^["']?` + prompts.Namespace + `\.enabled["']?[ \t]*:[ \t]*([^\s#]*).*(?:\n|$)`)
)

func (a *App) formerInstalls() installs.Store {
	return installs.Store{Path: a.Layout.in("template-installs.json")}
}

func stateFiles(a *App, _ secrets.Store) error {
	m := &movingState{l: a.Layout, files: map[string]atomicfile.States{}}
	m.readEntries()
	enabled, clean := m.enabledInConfig()
	stripped := m.enabledInPrompts(enabled)
	for key, on := range enabled {
		if !on {
			m.add(key, atomicfile.States{"paused": json.RawMessage(`{}`)})
		}
	}
	records, unread := a.formerInstalls().Load()
	if unread != nil {
		m.left = append(m.left, leftAsIs(unread))
	} else {
		m.records(records.Installs, stripped)
	}
	if err := m.write(); err != nil {
		return err
	}
	if m.changed {
		if err := atomicfile.Save(a.Layout.State(), m.rest); err != nil {
			return err
		}
	}
	for path, src := range stripped {
		if err := atomicfile.Write(path, []byte(src)); err != nil {
			m.left = append(m.left, leftAsIs(err))
		}
	}
	if err := clean(); err != nil {
		m.left = append(m.left, leftAsIs(err))
	}
	if path := a.formerInstalls().Path; unread == nil {
		m.left = append(m.left, removeIfThere(path), removeIfThere(path+".lock"))
	}
	return errors.Join(m.left...)
}

type movingState struct {
	l       Layout
	rest    atomicfile.States
	changed bool
	files   map[string]atomicfile.States
	left    []error
}

func (m *movingState) readEntries() {
	states, err := atomicfile.ReadStates(m.l.State())
	if err != nil {
		return
	}
	m.rest = states
	var bad []string
	for _, key := range slices.Sorted(maps.Keys(states)) {
		if !m.l.isAThing(key) {
			continue
		}
		entry, err := movedEntry(states[key])
		if err != nil {
			bad = append(bad, key)
		}
		if !m.add(key, entry) {
			continue
		}
		m.changed = true
		delete(states, key)
	}
	if len(bad) > 0 {
		m.left = append(m.left, m.l.setAside(m.l.State(), true, "state.json's entries for "+strings.Join(bad, ", ")+" couldn't be read, so each starts afresh"))
	}
}

func movedEntry(raw json.RawMessage) (atomicfile.States, error) {
	e := atomicfile.States{}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &e); err != nil {
			return nil, err
		}
	}
	for from, to := range map[string]string{"clock": "heard", "pausedPastRate": "paused"} {
		if v, ok := e[from]; ok {
			delete(e, from)
			if from == "pausedPastRate" && string(v) != "null" {
				v, _ = json.Marshal(map[string]json.RawMessage{"pastRate": v})
			}
			e[to] = v
		}
	}
	for field, v := range e {
		if empty := string(v); empty == "null" || empty == "[]" || empty == "{}" && field == "heard" {
			delete(e, field)
		}
	}
	return e, nil
}

func (m *movingState) add(key string, entry atomicfile.States) bool {
	if len(entry) == 0 {
		return true
	}
	path := m.l.StateOf(key)
	if m.files[path] == nil {
		had, err := atomicfile.ReadStates(path)
		if err != nil {
			m.left = append(m.left, leftAsIs(fmt.Errorf("%s: %w", path, err)))
			return false
		}
		m.files[path] = had
	}
	for field, v := range entry {
		if _, has := m.files[path][field]; !has {
			m.files[path][field] = v
		}
	}
	return true
}

func (m *movingState) write() error {
	for _, path := range slices.Sorted(maps.Keys(m.files)) {
		if err := atomicfile.WriteJSON(path, m.files[path]); err != nil {
			return err
		}
	}
	return nil
}

func (m *movingState) sectionOf(name string) string {
	path := automations.Path(m.l.Automations(), name)
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	src, _ := withoutEnabled(string(raw))
	d, err := automations.Parse(name, path, src)
	if err != nil {
		return ""
	}
	return d.Stored.Section
}

func (m *movingState) enabledInConfig() (enabled map[string]bool, clean func() error) {
	enabled = map[string]bool{}
	path := m.l.Config()
	note := func(key, value string) {
		of := formerEnabledKey.FindStringSubmatch(key)
		if of == nil || !names.Valid(of[2]) {
			return
		}
		section, name := of[1], of[2]
		s := Hooks
		if section == Streams.Name() {
			s = Streams
		} else if now := m.sectionOf(name); now != "" && now != section {
			return
		}
		was, set := enabled[s.key(name)]
		enabled[s.key(name)] = isOn(value) && (was || !set)
	}
	saved, err := (settings.Store{Path: path}).Saved()
	if err == nil {
		var keys []string
		for key, v := range saved {
			if formerEnabledKey.MatchString(key) {
				keys = append(keys, key)
				note(key, fmt.Sprint(v))
			}
		}
		return enabled, func() error {
			if len(keys) == 0 {
				return nil
			}
			return yamlfile.EditSection(path, "settings", func(s *yaml.Node) error {
				for _, key := range keys {
					yamlfile.Delete(s, key)
				}
				return nil
			})
		}
	}
	raw, unread := os.ReadFile(path)
	if unread != nil {
		return enabled, func() error { return unread }
	}
	for _, line := range formerEnabledLine.FindAllStringSubmatch(string(raw), -1) {
		note(line[1], line[2])
	}
	return enabled, func() error {
		to := formerEnabledLine.ReplaceAllString(string(raw), "")
		if to == string(raw) {
			return nil
		}
		return atomicfile.Write(path, []byte(to))
	}
}

func (m *movingState) enabledInPrompts(enabled map[string]bool) (stripped map[string]string) {
	stripped = map[string]string{}
	paths, _ := filepath.Glob(filepath.Join(automations.Prompts(m.l.Automations()), "*"+prompts.Ext))
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		src, on := withoutEnabled(string(raw))
		if src == string(raw) {
			continue
		}
		stripped[path] = src
		key := Hooks.key(strings.TrimSuffix(filepath.Base(path), prompts.Ext))
		if _, set := enabled[key]; !set {
			enabled[key] = on
		}
	}
	return stripped
}

func isOn(value string) bool {
	var on bool
	if err := yaml.Unmarshal([]byte(value), &on); err == nil {
		return on
	}
	return strings.EqualFold(strings.Trim(value, `"'`), "true")
}

func withoutEnabled(src string) (to string, on bool) {
	end := strings.Index(src, "\n---")
	if !strings.HasPrefix(src, "---") || end < 0 {
		return src, true
	}
	head := src[:end+1]
	line := formerEnabledInPrompt.FindStringSubmatch(head)
	if line == nil {
		return src, true
	}
	return formerEnabledInPrompt.ReplaceAllString(head, "") + src[end+1:], isOn(line[1])
}

func (m *movingState) records(recs map[string]installs.Record, stripped map[string]string) {
	for name, rec := range recs {
		s := m.l.storeHaving(name)
		if s == nil {
			continue
		}
		if src, ok := stripped[s.file(m.l, name)]; ok {
			if h, err := m.l.hashOnDisk(name); err == nil && h == rec.Installed {
				rec.Installed = templates.TextHash(src)
			}
		}
		raw, err := json.Marshal(rec)
		if err != nil {
			m.left = append(m.left, leftAsIs(err))
			continue
		}
		m.add(s.key(name), atomicfile.States{"template": raw})
	}
}
