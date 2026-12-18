package engine

import (
	"encoding/json"
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func reactorsFromTheirFirstTree(a *App, _ secrets.Store) error {
	if migratedUpTo(a.Layout) == 0 {
		return nil
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("the status reactors: %w", err))
	}
	for _, key := range []string{"reactor:notify of status changes", "reactor:log status changes"} {
		if err := g.edit(key, func(json.RawMessage) (json.RawMessage, error) { return json.RawMessage("null"), nil }); err != nil {
			return err
		}
	}
	return g.save()
}
