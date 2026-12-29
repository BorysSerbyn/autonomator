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
	return Parse(name, path, string(raw))
}

func Placed(dir string, d Definition) (Definition, error) {
	return Parse(d.Name(), filepath.Join(dir, d.Name(), File), d.Source())
}

func Stage(dir string, d Definition) (string, error) { return programs.Stage(dir, d.Name(), nil) }

func Write(dir string, d Definition, staged string) error {
	return programs.Place(staged, dir, d.Name(), File, []byte(d.Source()))
}

func Delete(dir, name string) error { return programs.Remove(dir, name) }
