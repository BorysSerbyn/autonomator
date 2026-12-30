package installation

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

type File struct{ name, path, description, source string }

func NewFile(name, path, description, source string) File {
	return File{name: name, path: path, description: description, source: source}
}

func (f File) Name() string        { return f.name }
func (f File) Path() string        { return f.path }
func (f File) Description() string { return f.description }
func (f File) Source() string      { return f.source }

func (f File) At(path string) File {
	f.path = path
	return f
}

type Broken struct {
	Name string    `json:"name"`
	Path string    `json:"path"`
	Why  said.Text `json:"why"`
}

func (b Broken) Error() string { return fmt.Sprintf("%s: %s", b.Path, b.Why) }
func (b Broken) Unwrap() error { return &said.Error{Text: b.Why} }

type Keys struct {
	Name        string `yaml:"name,omitempty"`
	Description string `yaml:"description,omitempty"`
}

func Describe(what any, name, path, source string, into any, keys *Keys) (File, error) {
	if err := Nameable(what, name); err != nil {
		return File{}, err
	}
	return Read(name, path, source, into, keys)
}

func Nameable(what any, name string) error {
	if !names.Valid(name) {
		return said.Errorf("%q can't name %s: lowercase letters, digits and dashes", name, what)
	}
	return nil
}

func CheckUsed(file, key, what string, used []string) error {
	for i, name := range used {
		if !names.Valid(name) {
			return fmt.Errorf("%s: %s %q: %s's name is lowercase letters, digits and dashes", file, key, name, what)
		}
		if slices.Contains(used[:i], name) {
			return fmt.Errorf("%s: %s %s twice", file, key, name)
		}
	}
	return nil
}

func Read(name, path, source string, into any, keys *Keys) (File, error) {
	file := filepath.Base(path)
	if strings.TrimSpace(source) == "" {
		return File{}, errors.New("the description file is empty")
	}
	if err := yamlfile.DecodeStrict([]byte(source), into); err != nil {
		return File{}, fmt.Errorf("%s: %w", file, err)
	}
	if keys.Name != "" && keys.Name != name {
		return File{}, fmt.Errorf("%s names it %q, not %q", file, keys.Name, name)
	}
	return NewFile(name, path, keys.Description, source), nil
}
