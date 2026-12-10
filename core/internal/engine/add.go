package engine

import (
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (a *App) DisableNew(name string, defs []settings.Setting) (undo func(), err error) {
	return a.disableNew(llmStore, name, defs)
}

func (a *App) disableNew(s *Store, name string, defs []settings.Setting) (undo func(), err error) {
	if why := a.NameTaken(name); why != "" {
		return nil, errors.New(why)
	}
	if err := a.setEnabled(s, name, defs, false); err != nil {
		return nil, err
	}
	return func() { _, _ = (settings.Store{Path: a.Layout.Config(), Extra: defs}).Reset(s.Key(name, "enabled")) }, nil
}

func add[T any](a *App, s *Store, f programs.Folder[T], name, from string, replace bool, defs []settings.Setting) (T, error) {
	var none T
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
