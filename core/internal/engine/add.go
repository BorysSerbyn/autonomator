package engine

import (
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (a *App) disableNew(s Store, name string, defs []settings.Setting) (undo func(), err error) {
	if why := a.NameTaken(name); why != "" {
		return nil, errors.New(why)
	}
	if err := a.setEnabled(s, name, defs, false); err != nil {
		return nil, err
	}
	return func() { _, _ = (settings.Store{Path: a.Layout.Config(), Extra: defs}).Reset(s.Key(name, "enabled")) }, nil
}

func add[T any](a *App, s Store, name string, defs []settings.Setting, replace bool, write func() (T, error)) (T, error) {
	defer a.forgetInstalls()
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
	x, err := write()
	if err != nil {
		undo()
	}
	return x, err
}
