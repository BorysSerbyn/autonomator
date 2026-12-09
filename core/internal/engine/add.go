package engine

import (
	"errors"
	"fmt"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

// Adding a program, a hook or a watcher from its file (and the executable
// beside it): what `routines create --kind program`, `hooks add` and
// `watchers add` do (replace: their update), and what installing a
// template of those kinds does. A new one is off and untrusted.

// DisableNew stores routines.<name>.enabled = false for a routine of
// either kind about to be written (defs are its settings), so it doesn't
// run on its schedule until it's enabled on purpose. It refuses a name
// already taken; undo removes the setting again.
func (a *App) DisableNew(name string, defs []settings.Setting) (undo func(), err error) {
	return a.disableNew(llmStore, name, defs)
}

// disableNew stores <group>.<name>.enabled = false for one of s's about to
// be added (defs are its settings): off before it exists, so the daemon
// never sees it on.
func (a *App) disableNew(s *Store, name string, defs []settings.Setting) (undo func(), err error) {
	if why := a.NameTaken(name); why != "" {
		return nil, errors.New(why)
	}
	if err := a.setEnabled(s, name, defs, false); err != nil {
		return nil, err
	}
	return func() { _, _ = (settings.Store{Path: a.Layout.Config(), Extra: defs}).Reset(s.Key(name, "enabled")) }, nil
}

// add adds what the file at from describes to folder f as name, or
// (replace) updates the one there; a new one is off first (s is its store,
// defs its settings), but with nil defs (a watcher: it runs once trusted).
// secrets are what it declares: a name a sign-in has already can't take
// them.
func add[T any](a *App, s *Store, f programs.Folder[T], name, from string, replace bool, defs []settings.Setting, secrets []programs.Secret) (T, error) {
	var none T
	if len(secrets) > 0 && a.SignIns().Taken(name, s.Noun) {
		return none, fmt.Errorf("%s is already a sign-in's name (`%s auth login %s`): give a %s with secrets another name", name, product.Command, name, s.Noun)
	}
	undo := func() {}
	switch {
	case replace:
	case defs == nil:
		if why := a.NameTaken(name); why != "" {
			return none, errors.New(why)
		}
	default:
		var err error
		if undo, err = a.disableNew(s, name, defs); err != nil {
			return none, err
		}
	}
	x, err := f.Add(name, from, replace)
	if err != nil {
		undo()
	}
	return x, err
}

// AddProgram adds the program described by the file at from as name (a
// new one paused), or (replace) updates the one there.
func (a *App) AddProgram(name, from string, replace bool) (programs.Program, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return programs.Program{}, err
	}
	parsed, err := programs.Parse(name, string(raw))
	if err != nil {
		return programs.Program{}, err
	}
	return add(a, programStore, programs.In(a.Layout.Programs()), name, from, replace, parsed.Settings(), parsed.Secrets)
}

// AddHook adds the hook whose file is at from as name (a new one off), or
// (replace) updates the one there. The event type it listens for must be
// one its watcher declares. An LLM hook's tools are the caller's to check.
func (a *App) AddHook(name, from string, replace bool) (hooks.Hook, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return hooks.Hook{}, err
	}
	parsed, err := hooks.Parse(name, from, string(raw))
	if err != nil {
		return hooks.Hook{}, err
	}
	if p := a.NoModel(); p != nil && parsed.Prompt != nil {
		return hooks.Hook{}, p.Err()
	}
	if err := a.CheckOn(parsed.On); err != nil {
		return hooks.Hook{}, err
	}
	var secrets []programs.Secret
	if parsed.Program != nil {
		secrets = parsed.Program.Secrets
	}
	return add(a, hookStore, hooks.In(a.Layout.Hooks()), name, from, replace, parsed.Settings(), secrets)
}

// AddWatcher adds the watcher whose description file is at from as name,
// or (replace) updates the one there. It runs once trusted.
func (a *App) AddWatcher(name, from string, replace bool) (watchers.Watcher, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return watchers.Watcher{}, err
	}
	parsed, err := watchers.Parse(name, string(raw))
	if err != nil {
		return watchers.Watcher{}, err
	}
	return add(a, watcherStore, watchers.In(a.Layout.Watchers()), name, from, replace, nil, parsed.Program.Secrets)
}
