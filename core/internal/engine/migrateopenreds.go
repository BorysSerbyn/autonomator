package engine

import (
	"encoding/json"
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const formerNotifyingKey = "reactor:notify of status changes"

func openRedsOnTheInbox(a *App, _ secrets.Store) error {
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
	in := keep(g, &inbox{})
	open := in.opened()
	for key, v := range memory {
		if v.Told {
			open = append(open, key)
		}
	}
	in.open.Store(&open)
	g.mu.Lock()
	delete(g.saved, formerNotifyingKey)
	delete(g.saved, "reactor:log status changes")
	g.mu.Unlock()
	return g.save()
}
