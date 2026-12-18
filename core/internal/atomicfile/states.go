package atomicfile

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
)

type States map[string]json.RawMessage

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

func Save[T any](path string, values map[string]T) error { return WriteJSON(path, values) }
