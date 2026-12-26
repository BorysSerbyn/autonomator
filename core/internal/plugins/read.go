package plugins

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func ReadIn(dir, name string) (Definition, error) { return readAt(name, filepath.Join(dir, name)) }

func readAt(name, folder string) (Definition, error) {
	path := filepath.Join(folder, File)
	raw, err := os.ReadFile(path)
	if err != nil {
		return Definition{}, err
	}
	return at(name, path, string(raw), folder)
}

func Placed(dir string, d Definition, staged string) (Definition, error) {
	return at(d.Name(), filepath.Join(dir, d.Name(), File), d.Source(), staged)
}

func at(name, path, source, from string) (Definition, error) {
	d, err := Parse(name, path, source)
	if err != nil || d.Spec.Command == "" {
		return d, err
	}
	folder, s := filepath.Dir(path), &d.Spec
	if !filepath.IsAbs(s.Dir) {
		s.Dir = filepath.Join(folder, s.Dir)
	}
	if isRelative(s.Command) {
		s.Command = filepath.Join(folder, s.Command)
	}
	resolvedFolder, err := filepath.EvalSymlinks(from)
	if err != nil {
		return Definition{}, err
	}
	d.Files = map[string]string{}
	for _, named := range append([]string{s.Command}, s.Args...) {
		if !filepath.IsAbs(named) {
			named = filepath.Join(s.Dir, named)
		}
		rel, inside := within(folder, named)
		if !inside {
			continue
		}
		file, err := filepath.EvalSymlinks(filepath.Join(from, rel))
		if err != nil {
			if named == s.Command {
				return Definition{}, fmt.Errorf("%s: there's no %s in the folder", File, rel)
			}
			continue
		}
		if rel, inside = within(resolvedFolder, file); !inside || !programs.IsFile(file) {
			continue
		}
		sum, err := programs.Checksum(file)
		if err != nil {
			return Definition{}, fmt.Errorf("%s: %s can't be read: %w", File, rel, err)
		}
		d.Files[filepath.Join(folder, rel)] = sum
	}
	return d, nil
}

func within(folder, path string) (rel string, inside bool) {
	return strings.CutPrefix(filepath.Clean(path), folder+string(filepath.Separator))
}
