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

const formerHookData = "hook-data"

func programDataByName(a *App, _ secrets.Store) error {
	l := a.Layout
	var left []error
	for _, from := range folders(l.in(formerHookData)) {
		left = append(left, leftAsIs(l.moveHookData(filepath.Base(from), from)))
	}
	for _, unused := range glob(l.ProgramData(""), "*.former") {
		left = append(left, leftAsIs(dropData(unused, strings.TrimSuffix(filepath.Base(unused), ".former"))))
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
		switch l.formerSection(name) {
		case formerHooks:
			if err := dropData(to, name); err != nil {
				return err
			}
		case formerRoutines:
			return dropData(from, name)
		default:
			if !exists(automations.Path(l.Automations(), name)) {
				return nil
			}
			return fmt.Errorf("%s can't be read, so nothing says which of %s and %s it uses", automations.Path(l.Automations(), name), from, to)
		}
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return os.Rename(from, to)
}

func dropData(unused, name string) error {
	logf("deleting %s, which %s doesn't use since its trigger changed", unused, name)
	return os.RemoveAll(unused)
}
