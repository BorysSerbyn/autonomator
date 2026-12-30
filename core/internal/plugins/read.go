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
	"github.com/BorysSerbyn/autonomator/core/internal/said"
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
	if err == nil && d.AccountOf != "" {
		return d.withItsPlugin(filepath.Dir(filepath.Dir(path))), nil
	}
	if err == nil {
		d.Files, err = codeOf(d.Spec, d.Folder, from)
	}
	return d, err
}

func (d Definition) withItsPlugin(dir string) Definition {
	of, err := accountable(d.AccountOf, filepath.Join(dir, d.AccountOf))
	if err != nil {
		d.Stopped = said.T("it's an account of "+d.AccountOf+", which ", said.TextOf(err))
		return d
	}
	d.PluginSource, d.Spec, d.Permissions, d.Datasets, d.Folder, d.Files = of.Source(), AccountSpec(d.Name(), of.Spec), of.Permissions, of.Datasets, of.Folder, of.Files
	return d
}

func accountable(name, folder string) (Definition, error) {
	path := filepath.Join(folder, File)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Definition{}, errors.New("isn't a plugin here")
	}
	var d Definition
	if err == nil {
		d, err = Parse(name, path, string(raw))
	}
	if d.AccountOf != "" {
		return d, fmt.Errorf("is itself an account of %s: make it an account of %s", d.AccountOf, d.AccountOf)
	}
	if err == nil {
		d, err = at(name, path, string(raw), folder)
	}
	if err != nil {
		return d, fmt.Errorf("doesn't load: %w", err)
	}
	return d, nil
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
	files, accountOf := filesIn(folder)
	if accountOf != "" {
		its, _ := filesIn(filepath.Join(filepath.Dir(folder), accountOf))
		files = append(files, its...)
	}
	return files
}

func filesIn(folder string) (files []string, accountOf string) {
	path := filepath.Join(folder, File)
	raw, err := os.ReadFile(path)
	if err != nil {
		return []string{folder}, ""
	}
	files = []string{path}
	d, err := resolvedAt(filepath.Base(folder), path, string(raw))
	if err != nil {
		return files, ""
	}
	for _, rel := range codeNamed(d.Spec, d.Folder) {
		file := filepath.Join(folder, rel)
		if target, err := filepath.EvalSymlinks(file); err == nil {
			file = target
		}
		files = append(files, file)
	}
	return files, d.AccountOf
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
			return nil, fmt.Errorf("%s: there's no %s in the folder (a command elsewhere is given by its absolute path)", File, rel)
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
	target, err := filepath.EvalSymlinks(filepath.Join(folder, rel))
	if err != nil {
		return "", err
	}
	if _, inside := within(folder, target); !inside {
		return programs.ChecksumText(target), nil
	}
	return programs.Checksum(target)
}

func within(folder, path string) (rel string, inside bool) {
	return strings.CutPrefix(filepath.Clean(path), folder+string(filepath.Separator))
}
