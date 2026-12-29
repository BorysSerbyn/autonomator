package datasets

import (
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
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
	if err != nil || d.Migrate == "" {
		return d, err
	}
	script := filepath.Base(d.Migrate)
	d.Migrate = filepath.Join(filepath.Dir(path), script)
	if d.Checksum, err = programs.Checksum(filepath.Join(from, script)); err != nil {
		return Definition{}, programs.Unread("migrate script", d.Migrate, err)
	}
	return d, nil
}

func Stage(dir string, d Definition) (string, error) {
	var scripts []string
	if d.Migrate != "" {
		scripts = append(scripts, programs.Beside(d.Path(), d.Migrate))
	}
	return programs.Stage(dir, d.Name(), scripts)
}

func Write(dir string, d Definition, staged string) error {
	return programs.Place(staged, dir, d.Name(), File, []byte(d.Source()))
}

func Delete(dir, name string) error { return programs.Remove(dir, name) }
