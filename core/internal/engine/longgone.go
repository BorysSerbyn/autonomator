package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func (a *App) longGone(o UserDefined) bool {
	return o.installed().goneBefore(time.Now().AddDate(0, 0, -a.Settings().Int("history.retention-days"))) && o.saved() != nil
}

func deleteSecretsOnceGone(o UserDefined) func(a *App) task {
	return func(a *App) task {
		if !a.longGone(o) {
			return task{}
		}
		return task{do: func(context.Context) error { return deleteSecrets(a.Plugins.Secrets, secretKeysOf(o)) }}
	}
}

func forgetOnceGone(o UserDefined) mutating {
	return func(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
		if !a.longGone(o) || slices.ContainsFunc(secretKeysOf(o), func(key string) bool {
			_, stored, err := secrets.Lookup(a.Plugins.Secrets, key)
			return stored || err != nil
		}) {
			return nil, nil
		}
		return []Mutation{&goneForgotten{o}}, nil
	}
}

type goneForgotten struct{ of UserDefined }

func (c *goneForgotten) apply(g *graph) (effect, error) {
	in := c.of.installed()
	if in.fileGone.Load() == nil {
		return effect{}, nil
	}
	did, err := g.forget(in.store, in.name)
	took, unread := g.takeIn(takenIn{Names: []string{in.name}})
	return did.and(took), errors.Join(err, unread)
}
