package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type Values struct {
	of  []Setting
	set map[string]any
}

func ValuesOf(defs []Setting, saved map[string]any) (Values, error) {
	v := Values{of: defs}
	var err error
	for _, def := range defs {
		raw, ok := saved[def.Key]
		if !ok {
			continue
		}
		if value, bad := def.Normalize(raw); bad != nil {
			err = errors.Join(err, bad)
		} else {
			v.set = put(v.set, def.Key, value)
		}
	}
	return v, err
}

func (v Values) States() []State {
	out := make([]State, len(v.of))
	for i, def := range v.of {
		out[i] = v.state(def)
	}
	return out
}

func (v Values) MarshalJSON() ([]byte, error) { return json.Marshal(v.set) }

func (v *Values) UnmarshalJSON(raw []byte) error {
	var saved map[string]any
	if err := decode(raw, &saved); err != nil {
		return err
	}
	var err error
	*v, err = ValuesOf(Registry, saved)
	return err
}

func (st *State) UnmarshalJSON(raw []byte) error {
	type plain State
	if err := decode(raw, (*plain)(st)); err != nil {
		return err
	}
	st.Value, st.Default = st.typed(st.Value), st.typed(st.Default)
	return nil
}

func (s Setting) typed(v any) any {
	if v == nil {
		return nil
	}
	if typed, err := s.Normalize(v); err == nil {
		return typed
	}
	return v
}

func decode(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return d.Decode(v)
}

func put(m map[string]any, key string, value any) map[string]any {
	if m == nil {
		m = map[string]any{}
	}
	m[key] = value
	return m
}

func (v Values) state(def Setting) State {
	st := State{Setting: def, Value: def.Default, IsDefault: true}
	if value, ok := v.set[def.Key]; ok {
		st.Value, st.IsDefault = value, false
	}
	st.ValueText, st.DefaultText = def.Text(st.Value), def.Text(def.Default)
	if def.Backend != "" && def.Backend != BackendKind(v.String(BackendSetting)) {
		st.Inactive = "only used " + whileOn(def.Backend)
	}
	return st
}

func whileOn(kind string) string {
	if kind == ModelAPI {
		return "when llm.backend is a model API"
	}
	return "with llm.backend " + kind
}

func (v Values) Get(key string) (State, error) {
	def, ok := lookupIn(v.of, key)
	if !ok {
		return State{}, unknownKey(key)
	}
	return v.state(def), nil
}

func (v Values) Value(key string) any {
	if value, ok := v.set[key]; ok {
		return value
	}
	def, _ := lookupIn(v.of, key)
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
