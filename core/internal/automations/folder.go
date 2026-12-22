package automations

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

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

func ReadIn(dir, name string, sums *programs.Checksums) (Definition, error) {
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
	h, err := Parse(name, path, string(raw))
	switch {
	case err != nil:
		return Definition{}, err
	case h.Program == nil:
		return Definition{}, fmt.Errorf("%s holds a prompt: a prompt is a file of its own (%s)", path, PromptPath(dir, name))
	}
	p, err := h.Program.In(folder, sums)
	h.Program = &p
	return h, err
}

func Partials(dir, source string) map[string]string {
	kept := map[string]string{}
	files, _ := programs.Files(Prompts(dir))
	var add func(source string)
	add = func(source string) {
		names, dynamic := prompts.PartialsIn(source)
		for _, f := range files {
			stem, prompt := strings.CutSuffix(f, prompts.Ext)
			name, partial := strings.CutPrefix(stem, prompts.PartialPrefix)
			if _, read := kept[name]; read || !prompt || !partial || !dynamic && !slices.Contains(names, name) {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(Prompts(dir), f))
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
