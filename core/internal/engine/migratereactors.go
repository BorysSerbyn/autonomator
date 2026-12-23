package engine

import "github.com/BorysSerbyn/autonomator/core/internal/secrets"

const formerNotifyingKey = "reactor:notify of status changes"

func reactorsFromTheirFirstTree(a *App, _ secrets.Store) error {
	if migratedUpTo(a.Layout) == 0 {
		return nil
	}
	states, err := a.Layout.readFormerState()
	if err != nil {
		return leftAsIs(err)
	}
	delete(states, formerNotifyingKey)
	return a.Layout.writeFormerState(states)
}
