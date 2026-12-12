package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

const (
	formerHooks       = "hooks"
	formerHookFile    = "hook.yaml"
	formerHookPrompt  = "hook.prompt"
	formerPrograms    = "programs"
	formerProgramFile = "program.yaml"
	movingHook        = ".moving-"
)

type formerHook struct {
	name, from, to string
	rename         [2]string
}

func (f formerHook) prompt() bool { return f.rename == [2]string{} }

func (l Layout) formerHooks() []formerHook {
	var out []formerHook
	routines, hooksDir := Routines.Files(l), Hooks.Files(l)
	files, _ := filepath.Glob(filepath.Join(l.Routines(), "*"+prompts.Ext))
	for _, path := range files {
		out = append(out, formerHook{name: strings.TrimSuffix(filepath.Base(path), prompts.Ext), from: path,
			to: filepath.Join(routines.Prompts(), filepath.Base(path))})
	}
	for _, dir := range folders(l.in(formerPrograms)) {
		name := filepath.Base(dir)
		out = append(out, formerHook{name: name, from: dir, to: filepath.Join(routines.Programs(), name),
			rename: [2]string{formerProgramFile, hooks.RoutineFile}})
	}
	for _, dir := range folders(l.in(formerHooks)) {
		name, moving := strings.CutPrefix(filepath.Base(dir), movingHook)
		if !moving && !exists(filepath.Join(dir, formerHookFile)) && !exists(filepath.Join(dir, formerHookPrompt)) {
			continue
		}
		switch {
		case exists(filepath.Join(dir, formerHookFile)):
			out = append(out, formerHook{name: name, from: dir, to: filepath.Join(hooksDir.Programs(), name), rename: [2]string{formerHookFile, hooks.HookFile}})
		case exists(filepath.Join(dir, formerHookPrompt)):
			out = append(out, formerHook{name: name, from: filepath.Join(dir, formerHookPrompt), to: filepath.Join(hooksDir.Prompts(), name+prompts.Ext)})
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

func (f formerHook) move() error {
	if exists(f.to) {
		return fmt.Errorf("%s can't move to %s, which is taken: delete one of them", f.from, f.to)
	}
	if err := os.MkdirAll(filepath.Dir(f.to), 0o700); err != nil {
		return err
	}
	if !f.prompt() {
		if err := os.Rename(filepath.Join(f.from, f.rename[0]), filepath.Join(f.from, f.rename[1])); err != nil && !errors.Is(err, os.ErrNotExist) {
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

func storeFolders(a *App, _ secrets.Store) error {
	l := a.Layout
	if err := l.setHooksAside(); err != nil {
		return err
	}
	former := l.formerHooks()
	if len(former) == 0 {
		return nil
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
	for _, f := range former {
		errs = append(errs, f.move())
	}
	_ = os.Remove(l.in(formerPrograms))
	errs = append(errs, a.installStore().Change(func(f *installs.File) error {
		for name, rec := range unedited {
			if h, err := a.installedHash(name); err == nil {
				rec.Installed = h
				f.Installs[name] = rec
			}
		}
		return nil
	}))
	return errors.Join(errs...)
}

func (l Layout) setHooksAside() error {
	var errs []error
	for _, dir := range folders(l.in(formerHooks)) {
		base := filepath.Base(dir)
		if strings.HasPrefix(base, movingHook) || !exists(filepath.Join(dir, formerHookFile)) && !exists(filepath.Join(dir, formerHookPrompt)) {
			continue
		}
		errs = append(errs, os.Rename(dir, filepath.Join(filepath.Dir(dir), movingHook+base)))
	}
	return errors.Join(errs...)
}
