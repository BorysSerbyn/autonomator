package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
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

func add(a *App, s Store, section, name string, defs []settings.Setting, replace bool, write func() (string, error)) (string, error) {
	defer a.Reread()
	undo := func() {}
	switch {
	case replace && !s.Exists(a, name):
		return "", said.Errorf("no %s %q to update; add it instead", said.NounOf(s.Name()), name)
	case replace:
	case defs == nil:
		if why := a.NameTaken(name); !why.IsZero() {
			return "", &said.Error{Text: why}
		}
	default:
		var err error
		if undo, err = a.disableNew(section, name, defs); err != nil {
			return "", err
		}
	}
	path, err := write()
	if err != nil {
		undo()
	}
	return path, err
}

func (a *App) writeAutomation(d automations.Definition) (string, error) {
	dir := a.Layout.Automations()
	staged, err := automations.Stage(dir, d)
	if err == nil {
		err = automations.Write(dir, d, staged)
	}
	return automations.Path(automations.OnDisk, dir, d.Name()), err
}
