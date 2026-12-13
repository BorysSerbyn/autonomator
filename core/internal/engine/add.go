package engine

import (
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/userfiles"

	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (a *App) disableNew(section, name string, defs []settings.Setting) (undo func(), err error) {
	if why := a.NameTaken(name); !why.IsZero() {
		return nil, &said.Error{Text: why}
	}
	if err := a.setEnabled(section, name, defs, false); err != nil {
		return nil, err
	}
	return func() {
		_, _ = (settings.Store{Path: a.Layout.Config(), Extra: defs}).Reset(settingKey(section, name, "enabled"))
	}, nil
}

func addFolder(a *App, w userfiles.Writer, s Store, name, from string, replace bool) (string, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return "", err
	}
	return add(a, s.Name(), name, nil, replace, func() (string, error) { return w.Write(s.folder(a.Layout), name, from, raw, replace) })
}

func add[T any](a *App, section string, name string, defs []settings.Setting, replace bool, write func() (T, error)) (T, error) {
	defer a.forgetInstalls()
	var none T
	undo := func() {}
	switch {
	case replace:
	case defs == nil:
		if why := a.NameTaken(name); !why.IsZero() {
			return none, &said.Error{Text: why}
		}
	default:
		var err error
		if undo, err = a.disableNew(section, name, defs); err != nil {
			return none, err
		}
	}
	x, err := write()
	if err != nil {
		undo()
	}
	return x, err
}
