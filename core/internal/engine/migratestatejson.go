package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const formerKeychainKey = "keychain"

func noStateFile(a *App, s secrets.Store) error {
	l := a.Layout
	forgotten := a.moveOut(formerKeychainKey, func(raw json.RawMessage) error {
		var keys []string
		if err := json.Unmarshal(raw, &keys); err != nil {
			return err
		}
		return deleteSecrets(s, slices.DeleteFunc(keys, func(key string) bool {
			_, rest, _ := strings.Cut(key, "/")
			name, _, _ := strings.Cut(rest, "/")
			return l.storeHaving(name) != nil
		}))
	})
	states, err := l.readFormerState()
	if err != nil {
		return leftAsIs(err)
	}
	maps.DeleteFunc(states, func(key string, raw json.RawMessage) bool {
		waits := l.isAThing(key) || strings.HasPrefix(key, streamKey) && hasRead(raw) ||
			slices.Contains([]string{formerCoreKey, formerNotifyingKey, formerToldKey, formerClockKey, formerKeychainKey}, key)
		return !waits
	})
	return errors.Join(forgotten, leftAsIs(l.writeFormerState(states)))
}

func (l Layout) formerState() string { return l.in("state.json") }

func (l Layout) readFormerState() (atomicfile.States, error) {
	states, err := atomicfile.ReadStates(l.formerState())
	if err == nil || errors.As(err, new(*fs.PathError)) {
		return states, err
	}
	return atomicfile.States{}, l.setAside(l.formerState(), false, "state.json couldn't be read, so nothing it held is loaded: "+err.Error())
}

func (l Layout) writeFormerState(states atomicfile.States) error {
	if len(states) == 0 {
		return removeIfThere(l.formerState())
	}
	return atomicfile.Save(l.formerState(), states)
}

func (a *App) moveOut(key string, convert func(raw json.RawMessage) error) error {
	states, err := a.Layout.readFormerState()
	raw, held := states[key]
	if err != nil || !held {
		return leftAsIs(err)
	}
	if err := convert(raw); err != nil {
		return leftAsIs(fmt.Errorf("state.json's entry for %s: %w", key, err))
	}
	if a.graph != nil {
		if err := a.graph.save(); err != nil {
			return err
		}
	}
	delete(states, key)
	return a.Layout.writeFormerState(states)
}

func (a *App) moveOutToTheGraph(key string, convert func(g *graph, raw json.RawMessage) error) error {
	return a.moveOut(key, func(raw json.RawMessage) error {
		g, err := a.state()
		if err != nil {
			return err
		}
		return convert(g, raw)
	})
}
