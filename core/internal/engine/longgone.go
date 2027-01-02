package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func (a *App) longGone(o needsTrust) bool {
	return o.installed().goneBefore(time.Now().AddDate(0, 0, -a.Settings().Int("history.retention-days"))) && o.saved() != nil
}

func deleteSecretsOnceGone(o needsTrust) acting {
	a := o.tendedBy().g.app
	return func() toOutside {
		if !a.longGone(o) {
			return toOutside{}
		}
		return doing(func(context.Context) error { return deleteSecrets(a.Plugins.Secrets, secretKeysOf(o)) })
	}
}

func forgetOnceGone(o needsTrust) changing[needsTrust] {
	a := o.tendedBy().g.app
	return func(context.Context, sequencer.Fired) (ownChange[needsTrust], error) {
		if !a.longGone(o) || slices.ContainsFunc(secretKeysOf(o), func(key string) bool {
			_, stored, err := secrets.Lookup(a.Plugins.Secrets, key)
			return stored || err != nil
		}) {
			return nil, nil
		}
		return func(w state.Write, o needsTrust) error { return holdNothing(w, o) }, nil
	}
}

func holdNothing(w state.Write, o savedFromFile) error {
	if hasFile(o) {
		return nil
	}
	return errors.Join(o.restore(w, atomicfile.States{}, o.Key()), o.dropLogs(w))
}

func (g *graph) isGone(key string) bool {
	return g.dataFolder().onDisk().whole() && !g.has(key) && !g.isARemotes(key)
}

func (n *notifyTool) toldOfGone() []string {
	return slices.DeleteFunc(n.toldRed(), func(key string) bool { return !n.g.isGone(key) })
}

func (n *notifyTool) forgetToldOfGone(tryAgain) (ownChange[*notifyTool], error) {
	gone := n.toldOfGone()
	if len(gone) == 0 {
		return nil, nil
	}
	return func(w state.Write, n *notifyTool) error { return n.notRedAnymore(w, gone...) }, nil
}
