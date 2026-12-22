package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const formerHookData = "hook-data"

func programDataByName(a *App, _ secrets.Store) error {
	l := a.Layout
	var left []error
	for _, from := range folders(l.in(formerHookData)) {
		left = append(left, leftAsIs(l.moveHookData(filepath.Base(from), from)))
	}
	if !exists(l.in(formerHookData)) {
		return errors.Join(left...)
	}
	for _, dir := range folders(automations.Programs(l.Automations())) {
		name := filepath.Base(dir)
		if link := l.in(formerHookData, name); l.sectionOf(name) == formerHooks && exists(l.ProgramData(name)) && !exists(link) {
			if err := os.Symlink(filepath.Join("..", filepath.Base(l.ProgramData("")), name), link); err != nil {
				logf("%s moved to %s, and no link is left where it was: %v", link, l.ProgramData(name), err)
			}
		}
	}
	_ = os.Remove(l.in(formerHookData))
	return errors.Join(left...)
}

func (l Layout) moveHookData(name, from string) error {
	to := l.ProgramData(name)
	if exists(to) {
		unused, aside := from, to+".former"
		if l.sectionOf(name) == formerHooks {
			unused = to
		}
		if exists(aside) {
			return fmt.Errorf("%s can't move to %s, which is taken", unused, aside)
		}
		if err := os.Rename(unused, aside); err != nil || unused == from {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return os.Rename(from, to)
}
