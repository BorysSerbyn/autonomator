package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const deletingRetry = time.Hour

func (a *App) longGone(o needsTrust) bool {
	return o.installed().goneBefore(time.Now().AddDate(0, 0, -a.Settings().Int("history.retention-days"))) && o.saved() != nil
}

func deleteSecretsOnceGone(o needsTrust) func(a *App) task {
	return func(a *App) task {
		if !a.longGone(o) {
			return task{}
		}
		return task{do: func(context.Context) error { return deleteSecrets(a.Plugins.Secrets, secretKeysOf(o)) }}
	}
}

func forgetOnceGone(o needsTrust) changing[needsTrust] {
	return func(_ context.Context, a *App, _ dispatch.Due) (ownChange[needsTrust], error) {
		if !a.longGone(o) || slices.ContainsFunc(secretKeysOf(o), func(key string) bool {
			_, stored, err := secrets.Lookup(a.Plugins.Secrets, key)
			return stored || err != nil
		}) {
			return nil, nil
		}
		return holdNothing, nil
	}
}

func holdNothing(o needsTrust) (bool, error) {
	if hasFile(o) {
		return false, nil
	}
	return true, errors.Join(o.restore(atomicfile.States{}, o.Key()), o.dropLogs())
}

func forgetToldOfGone(_ context.Context, a *App, _ dispatch.Due) (ownChange[*notifyTool], error) {
	gone := slices.DeleteFunc(a.graph.notifyTool().toldRed(), func(key string) bool { return a.graph.has(key) || a.graph.isARemotes(key) })
	if len(gone) == 0 {
		return nil, nil
	}
	return func(n *notifyTool) (bool, error) { return true, n.notRedAnymore(gone...) }, nil
}
