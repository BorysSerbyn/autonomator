package engine

import (
	"encoding/json"
	"fmt"
	"maps"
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
	states, err := a.Layout.readFormerState()
	if err != nil || states[formerNotifyingKey] == nil {
		return leftAsIs(err)
	}
	var memory map[string]struct {
		Told bool `json:"told"`
	}
	if err := json.Unmarshal(states[formerNotifyingKey], &memory); err != nil {
		return leftAsIs(fmt.Errorf("state.json's entry for %s: %w", formerNotifyingKey, err))
	}
	saved, err := atomicfile.Load[formerTold](states, formerToldKey)
	if err != nil {
		return leftAsIs(fmt.Errorf("state.json's entry for %s: %w", formerToldKey, err))
	}
	for _, key := range slices.Sorted(maps.Keys(memory)) {
		if memory[key].Told {
			saved.Told = append(saved.Told, key)
		}
	}
	if states[formerToldKey], err = json.Marshal(saved); err != nil {
		return err
	}
	delete(states, formerNotifyingKey)
	return a.Layout.writeFormerState(states)
}
