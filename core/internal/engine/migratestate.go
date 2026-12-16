package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func oneStateFile(a *App, _ secrets.Store) error {
	var errs []error
	for _, old := range []struct {
		path, key, prefix string
	}{{a.Layout.RunFacts(), "hooks", runsKey}, {a.Layout.Trust(), "routines", trustKey}} {
		if err := intoState(a.Layout.State(), old.path, old.key, old.prefix); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("%s: %w", old.path, err)))
		}
	}
	return errors.Join(errs...)
}

func intoState(state, path, key, prefix string) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var file map[string]json.RawMessage
	old := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &file); err != nil {
		return err
	}
	if err := json.Unmarshal(file[key], &old); file[key] != nil && err != nil {
		return err
	}
	have, err := atomicfile.ReadStates(state)
	if err != nil {
		return err
	}
	moved := map[string]json.RawMessage{}
	for name, v := range old {
		if _, ok := have[prefix+name]; !ok {
			moved[prefix+name] = v
		}
	}
	if err := atomicfile.Save(state, moved); err != nil {
		return err
	}
	return errors.Join(os.Remove(path), removeIfThere(path+".lock"))
}

func removeIfThere(path string) error {
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
