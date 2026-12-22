package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const (
	formerHookData = "hook-data"
	dataNotUsed    = ".former"
)

func programDataByName(a *App, _ secrets.Store) error {
	l := a.Layout
	var left []error
	for _, from := range folders(l.in(formerHookData)) {
		left = append(left, leftAsIs(l.moveHookData(filepath.Base(from), from)))
	}
	for _, unused := range glob(l.ProgramData(""), "*"+dataNotUsed) {
		left = append(left, leftAsIs(fmt.Errorf("%s is what %s kept when something else set it off, and it no longer looks there: take what you need from it, then delete it",
			unused, strings.TrimSuffix(filepath.Base(unused), dataNotUsed))))
	}
	if !exists(l.in(formerHookData)) {
		return errors.Join(left...)
	}
	for _, dir := range folders(automations.Programs(l.Automations())) {
		name := filepath.Base(dir)
		if link := l.in(formerHookData, name); l.formerSection(name) == formerHooks && exists(l.ProgramData(name)) && !exists(link) {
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
		unused, aside := from, to+dataNotUsed
		if l.formerSection(name) == formerHooks {
			unused = to
		}
		if had, err := os.ReadDir(unused); err != nil || len(had) > 0 || os.Remove(unused) != nil {
			if exists(aside) {
				return fmt.Errorf("%s can't move to %s, which is taken", unused, aside)
			}
			if err := os.Rename(unused, aside); err != nil {
				return err
			}
		}
		if unused == from {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return os.Rename(from, to)
}
