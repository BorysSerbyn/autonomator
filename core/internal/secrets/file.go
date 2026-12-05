package secrets

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

type file struct{ path string }

// InFile is a store kept in a JSON file only its owner can read.
func InFile(path string) Store { return file{path} }

func readFile(path string) (map[string]string, error) {
	m := map[string]string{}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

func (f file) Get(key string) (string, error) {
	m, err := readFile(f.path)
	if err != nil {
		return "", err
	}
	v, ok := m[key]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (f file) Set(key, value string) error {
	return atomicfile.UpdateJSON(f.path, readFile, func(m map[string]string) error {
		m[key] = value
		return nil
	})
}

func (f file) Delete(key string) error {
	return atomicfile.UpdateJSON(f.path, readFile, func(m map[string]string) error {
		delete(m, key)
		return nil
	})
}

func (f file) Keys() ([]string, error) {
	m, err := readFile(f.path)
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(m)), nil
}
