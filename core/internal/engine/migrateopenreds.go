package engine

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const (
	formerNotifyingKey = "reactor:notify of status changes"
	formerToldKey      = "reporter:notify of status changes"
)

type formerTold struct {
	Told []string `json:"told,omitempty"`
}

func openRedsOnTheReporter(a *App, _ secrets.Store) error {
	if a.graph == nil {
		if states, err := atomicfile.ReadStates(a.Layout.State()); err != nil || states[formerNotifyingKey] == nil {
			return nil
		}
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("what the status reactor had told: %w", err))
	}
	g.mu.Lock()
	raw, ok := g.saved[formerNotifyingKey]
	g.mu.Unlock()
	if !ok {
		return nil
	}
	var memory map[string]struct {
		Told bool `json:"told"`
	}
	if err := json.Unmarshal(raw, &memory); err != nil {
		return leftAsIs(fmt.Errorf("state.json's entry for %s: %w", formerNotifyingKey, err))
	}
	var told []string
	for key, v := range memory {
		if v.Told {
			told = append(told, key)
		}
	}
	slices.Sort(told)
	err = g.edit(formerToldKey, func(raw json.RawMessage) (json.RawMessage, error) {
		var saved formerTold
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &saved); err != nil {
				return nil, err
			}
		}
		saved.Told = append(saved.Told, told...)
		return json.Marshal(saved)
	})
	if err != nil {
		return leftAsIs(fmt.Errorf("what the status reactor had told: %w", err))
	}
	g.mu.Lock()
	delete(g.saved, formerNotifyingKey)
	delete(g.saved, "reactor:log status changes")
	g.mu.Unlock()
	return g.save()
}
