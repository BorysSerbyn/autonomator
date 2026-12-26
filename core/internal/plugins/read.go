package plugins

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

var scripts = strings.Fields(".awk .bash .bat .bb .cjs .cmd .cts .dart .dll .ex .exe .exs .fish .go .groovy .jar .jl .js .jsx .kts .lua " +
	".mjs .mts .php .pl .ps1 .py .pyz .r .rb .rs .scm .sh .swift .tcl .ts .tsx .wasm .zsh")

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
	d, err := resolvedAt(name, path, source)
	if err == nil {
		d.Files, err = codeOf(d.Spec, d.Folder, from)
	}
	return d, err
}

func resolvedAt(name, path, source string) (Definition, error) {
	d, err := Parse(name, path, source)
	if err != nil || d.Spec.Command == "" {
		return d, err
	}
	d.Folder = filepath.Dir(path)
	if s := &d.Spec; !filepath.IsAbs(s.Dir) {
		s.Dir = filepath.Join(d.Folder, s.Dir)
	}
	if s := &d.Spec; isRelative(s.Command) {
		s.Command = filepath.Join(d.Folder, s.Command)
	}
	return d, nil
}

func FilesIn(folder string) []string {
	path := filepath.Join(folder, File)
	raw, err := os.ReadFile(path)
	if err != nil {
		return []string{folder}
	}
	files := []string{path}
	d, err := resolvedAt(filepath.Base(folder), path, string(raw))
	if err != nil {
		return files
	}
	for _, rel := range codeNamed(d.Spec, d.Folder) {
		file := filepath.Join(folder, rel)
		if real, err := filepath.EvalSymlinks(file); err == nil {
			file = real
		}
		files = append(files, file)
	}
	return files
}

func OnDisk(dir, name string) (string, error) {
	return programs.FolderOnDisk(filepath.Join(dir, name), func(folder string) ([]string, error) { return FilesIn(folder), nil })
}

func codeNamed(s mcp.ServerSpec, folder string) (rels []string) {
	if rel, inside := within(folder, s.Command); inside {
		rels = append(rels, rel)
	}
	for _, arg := range s.Args {
		if !filepath.IsAbs(arg) {
			arg = filepath.Join(s.Dir, arg)
		}
		ext := strings.ToLower(filepath.Ext(arg))
		if rel, inside := within(folder, arg); inside && (ext == "" || slices.Contains(scripts, ext)) {
			rels = append(rels, rel)
		}
	}
	return rels
}

func codeOf(s mcp.ServerSpec, folder, from string) (map[string]string, error) {
	sums := map[string]string{}
	for _, rel := range codeNamed(s, folder) {
		path := filepath.Join(folder, rel)
		sum, err := checksum(from, rel)
		switch {
		case err == nil:
			sums[path] = sum
		case errors.Is(err, fs.ErrNotExist) && path == s.Command:
			return nil, fmt.Errorf("%s: there's no %s in the folder", File, rel)
		case !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrInvalid):
			return nil, fmt.Errorf("%s: %s can't be read: %w", File, rel, err)
		}
	}
	return sums, nil
}

func checksum(folder, rel string) (string, error) {
	folder, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(filepath.Join(folder, rel))
	if err != nil {
		return "", err
	}
	if _, inside := within(folder, real); !inside {
		return programs.ChecksumText(real), nil
	}
	return programs.Checksum(real)
}

func within(folder, path string) (rel string, inside bool) {
	return strings.CutPrefix(filepath.Clean(path), folder+string(filepath.Separator))
}
