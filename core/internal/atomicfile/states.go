package atomicfile

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"strings"
	"sync"
)

type States map[string]json.RawMessage

var saving sync.Mutex

func ReadStates(path string) (States, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return States{}, nil
	}
	if err != nil {
		return nil, err
	}
	s := States{}
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	return s, nil
}

func Load[T any](s States, key string) (T, error) {
	var v T
	raw, ok := s[key]
	if !ok {
		return v, nil
	}
	return v, json.Unmarshal(raw, &v)
}

func (s States) Keys(prefix string) []string {
	var out []string
	for key := range maps.Keys(s) {
		if strings.HasPrefix(key, prefix) {
			out = append(out, key)
		}
	}
	return out
}

func Save[T any](path string, values map[string]T) error {
	raws := map[string]json.RawMessage{}
	for key, v := range values {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		raws[key] = raw
	}
	return changeStates(path, func(s States) { maps.Copy(s, raws) })
}

func Forget(path string, keys ...string) error {
	return changeStates(path, func(s States) {
		for _, key := range keys {
			delete(s, key)
		}
	})
}

func changeStates(path string, change func(States)) error {
	saving.Lock()
	defer saving.Unlock()
	s, err := ReadStates(path)
	if err != nil {
		return err
	}
	change(s)
	return WriteJSON(path, s)
}
