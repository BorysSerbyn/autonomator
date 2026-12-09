package settings

import (
	"fmt"
	"time"
)

type Values struct {
	byKey map[string]State
}

func (s Store) Values() (Values, error) {
	all, err := s.List()
	if err != nil {
		return Values{}, err
	}
	v := Values{byKey: make(map[string]State, len(all))}
	for _, st := range all {
		v.byKey[st.Key] = st
	}
	return v, nil
}

func (v Values) Get(key string) (State, error) {
	st, ok := v.byKey[key]
	if !ok {
		return State{}, unknownKey(key)
	}
	return st, nil
}

func (v Values) Value(key string) any { return v.byKey[key].Value }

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
