package automations

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Disk interface {
	ReadFile(path string) ([]byte, error)
	Folders(dir string) ([]string, error)
	Files(dir string) ([]string, error)
}

const ProgramFile = "automation.yaml"

var ProgramFiles = []string{ProgramFile, "routine.yaml", "hook.yaml", "program.yaml"}

func Prompts(dir string) string { return filepath.Join(dir, "prompts") }

func Programs(dir string) string { return filepath.Join(dir, "programs") }

func PromptPath(dir, name string) string { return filepath.Join(Prompts(dir), name+prompts.Ext) }

func ProgramFileIn(d Disk, dir string) string {
	files, _ := d.Files(dir)
	for _, f := range ProgramFiles {
		if slices.Contains(files, f) {
			return filepath.Join(dir, f)
		}
	}
	return filepath.Join(dir, ProgramFile)
}

func Path(d Disk, dir, name string) string {
	if isPrompt(d, dir, name) {
		return PromptPath(dir, name)
	}
	return ProgramFileIn(d, filepath.Join(Programs(dir), name))
}

func isPrompt(d Disk, dir, name string) bool {
	files, _ := d.Files(Prompts(dir))
	return slices.Contains(files, name+prompts.Ext)
}

func isProgram(d Disk, dir, name string) bool {
	folders, _ := d.Folders(Programs(dir))
	return slices.Contains(folders, name)
}

func Exists(d Disk, dir, name string) bool { return isPrompt(d, dir, name) || isProgram(d, dir, name) }

func Names(d Disk, dir string) ([]string, error) {
	files, err := d.Files(Prompts(dir))
	programs, perr := d.Folders(Programs(dir))
	var out []string
	for _, f := range files {
		if name, ok := strings.CutSuffix(f, prompts.Ext); ok && !strings.HasPrefix(name, prompts.PartialPrefix) {
			out = append(out, name)
		}
	}
	for _, name := range programs {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out, errors.Join(err, perr)
}

func Read(d Disk, dir, name string) (Definition, error) {
	prompt, program := isPrompt(d, dir, name), isProgram(d, dir, name)
	switch {
	case prompt && program:
		return Definition{}, fmt.Errorf("it's both %s and %s: delete one (neither runs until then)", PromptPath(dir, name), filepath.Join(Programs(dir), name))
	case prompt:
		path := PromptPath(dir, name)
		raw, err := d.ReadFile(path)
		if err != nil {
			return Definition{}, err
		}
		return Parse(name, path, string(raw))
	case !program:
		return Definition{}, fs.ErrNotExist
	}
	folder := filepath.Join(Programs(dir), name)
	path := ProgramFileIn(d, folder)
	raw, err := d.ReadFile(path)
	if err != nil {
		return Definition{}, err
	}
	h, err := Parse(name, path, string(raw))
	switch {
	case err != nil:
		return Definition{}, err
	case h.Program == nil:
		return Definition{}, fmt.Errorf("%s holds a prompt: a prompt is a file of its own (%s)", path, PromptPath(dir, name))
	}
	p := *h.Program
	p.Executable = filepath.Join(folder, filepath.Base(p.Executable))
	if files, _ := d.Files(folder); !slices.Contains(files, filepath.Base(p.Executable)) {
		return Definition{}, fmt.Errorf("its executable %s is missing: add it again", p.Executable)
	}
	h.Program = &p
	return h, nil
}

func Partials(d Disk, dir string) *prompts.Set {
	set := &prompts.Set{Partials: map[string]string{}}
	files, _ := d.Files(Prompts(dir))
	for _, f := range files {
		stem, ok := strings.CutSuffix(f, prompts.Ext)
		name, partial := strings.CutPrefix(stem, prompts.PartialPrefix)
		if !ok || !partial {
			continue
		}
		path := filepath.Join(Prompts(dir), f)
		raw, err := d.ReadFile(path)
		if err == nil {
			set.Partials[name], err = prompts.Partial(name, raw)
		}
		if err != nil {
			delete(set.Partials, name)
			set.Broken = append(set.Broken, installation.Broken{Name: stem, Path: path, Why: said.TextOf(err)})
		}
	}
	return set
}

type onDisk struct{}

var OnDisk Disk = onDisk{}

func (onDisk) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

func (onDisk) Folders(dir string) ([]string, error) { return entries(dir, true) }

func (onDisk) Files(dir string) ([]string, error) { return entries(dir, false) }

func entries(dir string, folders bool) ([]string, error) {
	all, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var out []string
	for _, e := range all {
		if !strings.HasPrefix(e.Name(), ".") && e.IsDir() == folders && (folders || e.Type().IsRegular()) {
			out = append(out, e.Name())
		}
	}
	return out, err
}
