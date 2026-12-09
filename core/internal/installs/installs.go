package installs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

const SchemaVersion = 1

type Record struct {
	Template  string            `json:"template"`
	Kind      string            `json:"kind"`
	Version   string            `json:"version,omitempty"`
	Hash      string            `json:"hash"`
	Installed string            `json:"installed,omitempty"`
	Values    map[string]string `json:"values,omitempty"`
	Skipped   string            `json:"skipped,omitempty"`
	Matched   bool              `json:"matched,omitempty"`
}

var formerKinds = map[string]string{"watcher": "stream"}

type File struct {
	SchemaVersion int               `json:"schemaVersion"`
	Installs      map[string]Record `json:"installs"`
}

type Store struct{ Path string }

func (s Store) Load() (*File, error) { return load(s.Path) }

func load(path string) (*File, error) {
	f := &File{SchemaVersion: SchemaVersion, Installs: map[string]Record{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.SchemaVersion > SchemaVersion {
		return nil, fmt.Errorf("%s is from a newer version of the app (schema %d)", path, f.SchemaVersion)
	}
	if f.Installs == nil {
		f.Installs = map[string]Record{}
	}
	for name, r := range f.Installs {
		if kind, ok := formerKinds[r.Kind]; ok {
			r.Kind = kind
			f.Installs[name] = r
		}
	}
	f.SchemaVersion = SchemaVersion
	return f, nil
}

func (s Store) Change(fn func(f *File) error) error {
	return atomicfile.UpdateJSON(s.Path, load, fn)
}

func (s Store) Set(name string, r Record) error {
	return s.Change(func(f *File) error {
		f.Installs[name] = r
		return nil
	})
}

func (s Store) Forget(name string) error {
	return s.Change(func(f *File) error {
		delete(f.Installs, name)
		return nil
	})
}
