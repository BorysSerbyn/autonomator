package settings

import (
	"errors"
	"fmt"
	"time"
)

type Values struct {
	set   map[string]any
	extra []Setting
}

func (s Store) Values() (Values, error) {
	saved, err := s.read()
	v := Values{extra: s.Extra}
	for _, defs := range [][]Setting{Registry, s.Extra} {
		for _, def := range defs {
			raw, ok := saved[def.Key]
			if !ok {
				continue
			}
			if value, bad := def.Normalize(raw); bad != nil {
				err = errors.Join(err, fmt.Errorf("config %s: %w", s.Path, bad))
			} else {
				v.set = put(v.set, def.Key, value)
			}
		}
	}
	return v, err
}

func put(m map[string]any, key string, value any) map[string]any {
	if m == nil {
		m = map[string]any{}
	}
	m[key] = value
	return m
}

func (v Values) setting(key string) (Setting, bool) {
	if def, ok := lookupIn(v.extra, key); ok {
		return def, true
	}
	return Lookup(key)
}

func (v Values) state(def Setting) State {
	st := State{Setting: def, Value: def.Default, IsDefault: true}
	if value, ok := v.set[def.Key]; ok {
		st.Value, st.IsDefault = value, false
	}
	st.ValueText, st.DefaultText = def.Text(st.Value), def.Text(def.Default)
	if backend := v.String("llm.backend"); def.Backend != "" && def.Backend != backend {
		st.Inactive = "only used with llm.backend " + def.Backend
	}
	return st
}

func (v Values) Get(key string) (State, error) {
	def, ok := v.setting(key)
	if !ok {
		return State{}, unknownKey(key)
	}
	return v.state(def), nil
}

func (v Values) Value(key string) any {
	if value, ok := v.set[key]; ok {
		return value
	}
	def, _ := v.setting(key)
	return def.Default
}

func (v Values) Bool(key string) bool { b, _ := v.Value(key).(bool); return b }

func (v Values) Int(key string) int { n, _ := v.Value(key).(int); return n }

func (v Values) Float(key string) float64 { f, _ := v.Value(key).(float64); return f }

func (v Values) String(key string) string { s, _ := v.Value(key).(string); return s }

func (v Values) List(key string) []string { l, _ := v.Value(key).([]string); return l }

func (v Values) Duration(key string) (time.Duration, error) {
	s := v.String(key)
	d, err := ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%s %q: %w", key, s, err)
	}
	return d, nil
}
