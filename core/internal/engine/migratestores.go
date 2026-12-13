package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

const (
	movedPrompts      = "prompts"
	movedPrograms     = "programs"
	movedProgramFile  = "automation.yaml"
	formerRoutines    = "routines"
	formerHooks       = "hooks"
	formerHookFile    = "hook.yaml"
	formerHookPrompt  = "hook.prompt"
	formerPrograms    = "programs"
	formerMoving      = ".moving-"
	formerPromptsDir  = "prompts"
	formerProgramsDir = "programs"
)

type formerHook struct {
	name, from, to string
	file           string
}

func (f formerHook) prompt() bool { return f.file == "" }

func (l Layout) formerHooks() []formerHook {
	var out []formerHook
	prompt := func(name, from string) {
		out = append(out, formerHook{name: name, from: from, to: filepath.Join(l.Automations(), movedPrompts, name+prompts.Ext)})
	}
	program := func(name, from, file string) {
		out = append(out, formerHook{name: name, from: from, to: filepath.Join(l.Automations(), movedPrograms, name), file: file})
	}
	promptsIn := func(dir string) {
		files, _ := filepath.Glob(filepath.Join(dir, "*"+prompts.Ext))
		for _, path := range files {
			prompt(strings.TrimSuffix(filepath.Base(path), prompts.Ext), path)
		}
	}
	programsIn := func(dir string) {
		for _, d := range folders(dir) {
			for _, file := range []string{movedProgramFile, "routine.yaml", formerHookFile, "program.yaml"} {
				if exists(filepath.Join(d, file)) {
					program(filepath.Base(d), d, file)
					break
				}
			}
		}
	}
	promptsIn(l.in(formerRoutines))
	promptsIn(l.in(formerRoutines, formerPromptsDir))
	programsIn(l.in(formerRoutines, formerProgramsDir))
	programsIn(l.in(formerPrograms))
	fourFolders := migratedUpTo(l) > storeFoldersStep
	for _, dir := range folders(l.in(formerHooks)) {
		name, _ := strings.CutPrefix(filepath.Base(dir), formerMoving)
		switch {
		case fourFolders && name == formerPromptsDir:
			promptsIn(dir)
		case fourFolders && name == formerProgramsDir:
			programsIn(dir)
		case exists(filepath.Join(dir, formerHookFile)):
			program(name, dir, formerHookFile)
		case exists(filepath.Join(dir, formerHookPrompt)):
			prompt(name, filepath.Join(dir, formerHookPrompt))
		case name == formerPromptsDir:
			promptsIn(dir)
		case name == formerProgramsDir:
			programsIn(dir)
		}
	}
	return out
}

func (a *App) hashAnywhere(name string) (string, error) {
	for _, f := range a.Layout.formerHooks() {
		if f.name == name {
			return f.hash()
		}
	}
	return a.installedHash(name)
}

func (f formerHook) hash() (string, error) {
	if filepath.Base(f.from) == formerHookPrompt {
		return dirHash(filepath.Dir(f.from))
	}
	if f.prompt() {
		return templates.FileHash(f.from)
	}
	return dirHash(f.from)
}

func (f formerHook) movedHash() (string, error) {
	if f.prompt() {
		return templates.FileHash(f.to)
	}
	return dirHash(f.to)
}

func (f formerHook) move() error {
	if exists(f.to) {
		return fmt.Errorf("%s can't move to %s, which is taken: rename the one at %s to a name not in use, or delete it, then run any command to finish", f.from, f.to, f.from)
	}
	if err := os.MkdirAll(filepath.Dir(f.to), 0o700); err != nil {
		return err
	}
	if !f.prompt() && f.file != movedProgramFile {
		if err := os.Rename(filepath.Join(f.from, f.file), filepath.Join(f.from, movedProgramFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := os.Rename(f.from, f.to); err != nil {
		return err
	}
	if filepath.Base(f.from) == formerHookPrompt {
		_ = os.Remove(filepath.Dir(f.from))
	}
	return nil
}

func automationsFolder(a *App, _ secrets.Store) error {
	l := a.Layout
	former := l.formerHooks()
	if len(former) == 0 {
		return errors.Join(l.formerLeftovers(nil)...)
	}
	records, err := a.installStore().Load()
	if err != nil {
		return err
	}
	unedited := map[string]installs.Record{}
	for _, f := range former {
		if rec, ok := records.Installs[f.name]; ok {
			if h, err := f.hash(); err == nil && h == rec.Installed {
				unedited[f.name] = rec
			}
		}
	}
	var errs []error
	moved, stayed := map[string]formerHook{}, map[string]bool{}
	for _, f := range former {
		err := f.move()
		if err == nil {
			moved[f.name] = f
		}
		if err != nil {
			stayed[f.from], stayed[filepath.Dir(f.from)] = true, true
		}
		errs = append(errs, leftAsIs(err))
	}
	for _, dir := range []string{l.in(formerRoutines, formerPromptsDir), l.in(formerRoutines, formerProgramsDir), l.in(formerRoutines),
		l.in(formerHooks, formerPromptsDir), l.in(formerHooks, formerProgramsDir), l.in(formerHooks), l.in(formerPrograms)} {
		_ = os.Remove(dir)
	}
	errs = append(errs, l.formerLeftovers(stayed)...)
	errs = append(errs, a.installStore().Change(func(f *installs.File) error {
		for name, rec := range unedited {
			fh, ok := moved[name]
			if !ok {
				continue
			}
			if h, err := fh.movedHash(); err == nil {
				rec.Installed = h
				f.Installs[name] = rec
			}
		}
		return nil
	}))
	return errors.Join(errs...)
}

func (l Layout) formerLeftovers(reported map[string]bool) []error {
	var out []error
	for _, dir := range []string{l.in(formerRoutines), l.in(formerHooks), l.in(formerPrograms)} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") && !strings.HasPrefix(e.Name(), formerMoving) {
				continue
			}
			path := filepath.Join(dir, e.Name())
			if reported[path] {
				continue
			}
			out = append(out, leftAsIs(fmt.Errorf("%s wasn't moved to %s: move it there by hand, or delete it", path, l.Automations())))
		}
	}
	return out
}
