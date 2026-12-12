package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const (
	formerHooks         = "hooks"
	formerHookFile      = "hook.yaml"
	formerHookPrompt    = "hook.prompt"
	formerPrograms      = "programs"
	formerProgramFile   = "program.yaml"
	formerHookSettings  = "hooks."
	formerProgramSecret = "program"
	formerHookSecret    = "hook"
)

type formerRoutine struct {
	name, from string
	files      map[string]string
	secret     string
	data       string
}

func (l Layout) formerRoutines() []formerRoutine {
	var out []formerRoutine
	prompts, _ := filepath.Glob(filepath.Join(l.Routines(), "*"+prompts.Ext))
	for _, path := range prompts {
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if !strings.HasPrefix(name, "_") {
			out = append(out, formerRoutine{name: name, from: path})
		}
	}
	for _, dir := range folders(l.in(formerPrograms)) {
		out = append(out, formerRoutine{name: filepath.Base(dir), from: dir, files: map[string]string{formerProgramFile: routines.DescriptionFile},
			secret: formerProgramSecret, data: l.in("program-data", filepath.Base(dir))})
	}
	for _, dir := range folders(l.in(formerHooks)) {
		out = append(out, formerRoutine{name: filepath.Base(dir), from: dir,
			files:  map[string]string{formerHookFile: routines.DescriptionFile, formerHookPrompt: routines.PromptFile},
			secret: formerHookSecret, data: l.in("hook-data", filepath.Base(dir))})
	}
	return out
}

func (a *App) hashAnywhere(name string) (string, error) {
	for _, f := range a.Layout.formerRoutines() {
		if f.name == name {
			return f.hash()
		}
	}
	return a.installedHash(name)
}

func (f formerRoutine) hash() (string, error) {
	if f.files == nil {
		return templates.FileHash(f.from)
	}
	return dirHash(f.from)
}

func (f formerRoutine) move(l Layout) error {
	to := filepath.Join(l.Routines(), f.name)
	if exists(to) {
		return fmt.Errorf("%s can't move to %s, which is taken: delete one of them", f.from, to)
	}
	if f.files == nil {
		if err := os.MkdirAll(to, 0o700); err != nil {
			return err
		}
		return os.Rename(f.from, filepath.Join(to, routines.PromptFile))
	}
	for former, now := range f.files {
		if err := os.Rename(filepath.Join(f.from, former), filepath.Join(f.from, now)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := os.MkdirAll(l.Routines(), 0o700); err != nil {
		return err
	}
	if err := os.Rename(f.from, to); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.RoutineData(f.name)), 0o700); err != nil {
		return err
	}
	return move(f.data, l.RoutineData(f.name))
}

func oneRoutineFolder(a *App, s secrets.Store) error {
	l := a.Layout
	former := l.formerRoutines()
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
	secretsOf := map[string]string{}
	for _, f := range former {
		if err := f.move(l); err != nil {
			errs = append(errs, err)
			continue
		}
		if f.secret != "" {
			secretsOf[f.name] = f.secret
		}
	}
	for _, dir := range []string{formerPrograms, formerHooks, "program-data", "hook-data"} {
		_ = os.Remove(l.in(dir))
	}
	errs = append(errs, routineSettings(l), routineSecrets(a, s, secretsOf))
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

func routineSettings(l Layout) error {
	raw, err := os.ReadFile(l.Config())
	if err != nil {
		return nil
	}
	var f struct {
		Settings map[string]any `yaml:"settings"`
	}
	if yaml.Unmarshal(raw, &f) != nil {
		return nil
	}
	found := false
	for key := range f.Settings {
		found = found || strings.HasPrefix(key, formerHookSettings)
	}
	if !found {
		return nil
	}
	return yamlfile.EditSection(l.Config(), "settings", func(s *yaml.Node) error {
		for i := 0; i+1 < len(s.Content); i += 2 {
			if rest, ok := strings.CutPrefix(s.Content[i].Value, formerHookSettings); ok {
				moveSetting(s, s.Content[i].Value, Routines.Name()+"."+rest)
				i -= 2
			}
		}
		return nil
	})
}

func routineSecrets(a *App, s secrets.Store, formerOf map[string]string) error {
	if s == nil || len(formerOf) == 0 {
		return nil
	}
	found, _, _ := Routines.load(a.Layout)
	var errs []error
	for _, x := range found {
		former, ok := formerOf[x.Name()]
		if !ok {
			continue
		}
		for _, sec := range x.secrets() {
			errs = append(errs, moveSecret(s, SecretKey(former, x.Name(), sec.Name), secretOf(Routines, x.Name(), sec).Key))
		}
	}
	return errors.Join(errs...)
}
