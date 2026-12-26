package automations

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
)

const ProgramFile = "automation.yaml"

var ProgramFiles = []string{ProgramFile, "routine.yaml", "hook.yaml", "program.yaml"}

func Prompts(dir string) string { return filepath.Join(dir, "prompts") }

func Programs(dir string) string { return filepath.Join(dir, "programs") }

func PromptPath(dir, name string) string { return filepath.Join(Prompts(dir), name+prompts.Ext) }

func ProgramFileIn(dir string) string {
	for _, f := range ProgramFiles {
		if path := filepath.Join(dir, f); programs.IsFile(path) {
			return path
		}
	}
	return filepath.Join(dir, ProgramFile)
}

func Path(dir, name string) string {
	if isPrompt(dir, name) {
		return PromptPath(dir, name)
	}
	return ProgramFileIn(filepath.Join(Programs(dir), name))
}

func isPrompt(dir, name string) bool { return programs.IsFile(PromptPath(dir, name)) }

func isProgram(dir, name string) bool { return programs.IsFolder(filepath.Join(Programs(dir), name)) }

func Names(dir string) ([]string, error) {
	files, err := programs.Files(Prompts(dir))
	programs, perr := programs.Folders(Programs(dir))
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

func ReadIn(dir, name string) (Definition, error) {
	prompt, program := isPrompt(dir, name), isProgram(dir, name)
	switch {
	case prompt && program:
		return Definition{}, fmt.Errorf("it's both %s and %s: delete one (neither runs until then)", PromptPath(dir, name), filepath.Join(Programs(dir), name))
	case prompt:
		path := PromptPath(dir, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			return Definition{}, err
		}
		return Parse(name, path, string(raw))
	case !program:
		return Definition{}, fs.ErrNotExist
	}
	folder := filepath.Join(Programs(dir), name)
	path := ProgramFileIn(folder)
	raw, err := os.ReadFile(path)
	if err != nil {
		return Definition{}, err
	}
	h, err := programAt(name, path, string(raw), folder)
	if err == nil && h.Program == nil {
		return Definition{}, fmt.Errorf("%s holds a prompt: a prompt is a file of its own (%s)", path, PromptPath(dir, name))
	}
	return h, err
}

func Placed(dir string, d Definition, staged string) (Definition, error) {
	if d.Program == nil {
		return Parse(d.Name(), PromptPath(dir, d.Name()), d.Source())
	}
	return programAt(d.Name(), filepath.Join(Programs(dir), d.Name(), ProgramFile), d.Source(), staged)
}

func programAt(name, path, source, from string) (Definition, error) {
	d, err := Parse(name, path, source)
	if err != nil || d.Program == nil {
		return d, err
	}
	p, err := d.Program.In(filepath.Dir(path), from)
	d.Program = &p
	return d, err
}

func OnDisk(dir string) func(name string) (string, error) {
	partials := sync.OnceValues(func() (string, error) {
		files, err := partialFiles(dir)
		there, unread := programs.OnDisk(files...)
		return there, errors.Join(err, unread)
	})
	return func(name string) (string, error) {
		folder, err := programs.FolderOnDisk(filepath.Join(Programs(dir), name), programs.PathsIn)
		prompt, unread := programs.OnDisk(PromptPath(dir, name))
		if err = errors.Join(err, unread); prompt == "" {
			return folder, err
		}
		with, unread := partials()
		return prompt + with + folder, errors.Join(err, unread)
	}
}

func partialFiles(dir string) (files []string, err error) {
	in, err := programs.Files(Prompts(dir))
	for _, f := range in {
		if strings.HasPrefix(f, prompts.PartialPrefix) {
			files = append(files, filepath.Join(Prompts(dir), f))
		}
	}
	return files, err
}

func Partials(dir, source string) map[string]string {
	kept := map[string]string{}
	files := sync.OnceValue(func() []string {
		in, _ := partialFiles(dir)
		return in
	})
	var add func(source string)
	add = func(source string) {
		names, dynamic := prompts.PartialsIn(source)
		if len(names) == 0 {
			return
		}
		for _, path := range files() {
			stem, prompt := strings.CutSuffix(filepath.Base(path), prompts.Ext)
			name := strings.TrimPrefix(stem, prompts.PartialPrefix)
			if _, read := kept[name]; read || !prompt || !dynamic && !slices.Contains(names, name) {
				continue
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			if text, err := prompts.Partial(name, raw); err == nil {
				kept[name] = text
				add(text)
			}
		}
	}
	add(source)
	return kept
}
