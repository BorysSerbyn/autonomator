package engine

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func whichHeardPings(a *App, s secrets.Store) error {
	if err := a.Layout.sees(Hooks); err != nil {
		return err
	}
	l := a.Layout
	names, _ := Hooks.names(l)
	for key := range l.savedOfThings() {
		if name, ok := strings.CutPrefix(key, automationKey); ok && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if a.graph != nil && len(names) > 0 {
		return leftAsIs(errWaitsForStart)
	}
	var left []error
	for _, name := range names {
		_, stored, err := secrets.Lookup(s, pingKey(name))
		if !stored && !errors.Is(err, secrets.ErrLocked) {
			continue
		}
		path := l.StateOf(Hooks.key(name))
		states, err := atomicfile.ReadStates(path)
		if err == nil {
			states["heardPings"] = json.RawMessage("true")
			err = atomicfile.WriteJSON(path, states)
		}
		left = append(left, leftAsIs(err))
	}
	return errors.Join(left...)
}
