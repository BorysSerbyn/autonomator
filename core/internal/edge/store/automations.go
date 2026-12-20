package store

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

type Automations struct{ Dir string }

func (s Automations) Prompts() string { return automations.Prompts(s.Dir) }

func (s Automations) Path(name string) string {
	return automations.Path(automations.OnDisk, s.Dir, name)
}

func (s Automations) programs() programs.Folder[automations.Definition] {
	return programs.Folder[automations.Definition]{Dir: automations.Programs(s.Dir), Noun: edge.Noun, Create: "create",
		Read: func(dir string) (automations.Definition, error) { return s.read(filepath.Base(dir)) },
		File: func(dir string) string { return automations.ProgramFileIn(automations.OnDisk, dir) },
		Check: func(name, from string, raw []byte) (string, []string, error) {
			h, err := automations.Parse(name, from, string(raw))
			if err == nil {
				err = automations.RequireOutcome(h)
			}
			if err != nil {
				return "", nil, err
			}
			return automations.ProgramFile, []string{programs.Beside(from, h.Program.Executable)}, nil
		}}
}

func (s Automations) read(name string) (automations.Definition, error) {
	return automations.Read(automations.OnDisk, s.Dir, name)
}

func (s Automations) Write(name, from string, raw []byte, replace bool) (automations.Definition, error) {
	if !names.Valid(name) {
		return automations.Definition{}, fmt.Errorf("%q can't name an %s: lowercase letters, digits and dashes", name, edge.Noun)
	}
	h, err := automations.Parse(name, from, string(raw))
	if err == nil {
		err = automations.RequireOutcome(h)
	}
	if err != nil {
		return automations.Definition{}, err
	}
	switch exists := automations.Exists(automations.OnDisk, s.Dir, name); {
	case exists && !replace:
		return automations.Definition{}, fmt.Errorf("%s %q already exists (%s); update it instead", edge.Noun, name, s.Path(name))
	case !exists && replace:
		return automations.Definition{}, fmt.Errorf("no %s %q to update; add it instead", edge.Noun, name)
	}
	prompt := automations.PromptPath(s.Dir, name)
	if h.Program != nil {
		out, err := s.programs().Write(name, from, raw, s.programs().Exists(name))
		if err == nil {
			_ = os.Remove(prompt)
		}
		return out, err
	}
	if err := os.MkdirAll(s.Prompts(), 0o700); err != nil {
		return automations.Definition{}, err
	}
	if err := atomicfile.Write(prompt, raw); err != nil {
		return automations.Definition{}, err
	}
	if s.programs().Exists(name) {
		if _, err := s.programs().Delete(name); err != nil {
			return automations.Definition{}, err
		}
	}
	return s.read(name)
}

func (s Automations) Delete(name string) (string, error) {
	if p := automations.PromptPath(s.Dir, name); names.Valid(name) && s.Path(name) == p {
		return p, os.Remove(p)
	}
	return s.programs().Delete(name)
}

func (s Automations) Add(name, from string, replace bool) (automations.Definition, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return automations.Definition{}, err
	}
	return s.Write(name, from, raw, replace)
}
