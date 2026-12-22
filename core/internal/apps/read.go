package apps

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
	d.Checksums = map[string]string{}
	for what, script := range map[string]*string{"running": &d.Running, "start": &d.Start, "stop": &d.Stop} {
		*script = filepath.Join(filepath.Dir(path), filepath.Base(*script))
		if d.Checksums[*script], err = sums.Of(*script); err != nil {
			return Definition{}, programs.Unread(what+" script", *script, err)
		}
	}
	return d, nil
}
