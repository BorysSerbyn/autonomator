package streams

import (
	"os"
	"path/filepath"
)

func ReadIn(dir, name string) (Definition, error) {
	path := filepath.Join(dir, name, File)
	raw, err := os.ReadFile(path)
	if err != nil {
		return Definition{}, err
	}
	return at(name, path, string(raw), filepath.Dir(path))
}

func Placed(dir string, d Definition, staged string) (Definition, error) {
	return at(d.Name(), filepath.Join(dir, d.Name(), File), d.Source(), staged)
}

func at(name, path, source, from string) (Definition, error) {
	d, err := Parse(name, path, source)
	if err != nil {
		return Definition{}, err
	}
	d.Program, err = d.In(filepath.Dir(path), from)
	return d, err
}
