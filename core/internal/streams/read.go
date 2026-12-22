package streams

import (
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func ReadIn(dir, name string, sums *programs.Checksums) (Definition, error) {
	path := filepath.Join(dir, name, File)
	raw, err := os.ReadFile(path)
	if err != nil {
		return Definition{}, err
	}
	d, err := Parse(name, path, string(raw))
	if err != nil {
		return Definition{}, err
	}
	d.Program, err = d.In(filepath.Dir(path), sums)
	return d, err
}
