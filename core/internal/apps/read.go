package apps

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
	if err != nil {
		return Definition{}, err
	}
	d.Checksums = map[string]string{}
	for what, script := range map[string]*string{"running": &d.Running, "start": &d.Start, "stop": &d.Stop} {
		file := filepath.Base(*script)
		*script = filepath.Join(filepath.Dir(path), file)
		if d.Checksums[*script], err = programs.Checksum(filepath.Join(from, file)); err != nil {
			return Definition{}, programs.Unread(what+" script", *script, err)
		}
	}
	return d, nil
}
