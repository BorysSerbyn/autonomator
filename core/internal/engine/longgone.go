package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const (
	deletingSecretsOfTheGone = "delete the secrets of what's long gone"
	forgettingTheGone        = "forget what's long gone"
)

func (g *graph) deleteSecretsOfTheGone(context.Context, dispatch.Due) error {
	var failed error
	for _, o := range g.app.longGone() {
		failed = errors.Join(failed, deleteSecrets(g.app.Plugins.Secrets, secretKeysOf(o)))
	}
	return failed
}

func forgetTheGone(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	var gone []*Installed
	for _, o := range a.longGone() {
		if !slices.ContainsFunc(secretKeysOf(o), func(key string) bool {
			_, stored, err := secrets.Lookup(a.Plugins.Secrets, key)
			return stored || err != nil
		}) {
			gone = append(gone, o.installed())
		}
	}
	if len(gone) == 0 {
		return nil, nil
	}
	return []Mutation{&goneForgotten{gone}}, nil
}

func (a *App) longGone() (gone []UserDefined) {
	before := time.Now().AddDate(0, 0, -a.Settings().Int("history.retention-days"))
	for _, o := range allKept[UserDefined](a.graph) {
		if o.installed().goneBefore(before) && o.(saver).saved() != nil {
			gone = append(gone, o)
		}
	}
	return gone
}

type goneForgotten struct{ Installed []*Installed }

func (c *goneForgotten) apply(g *graph) (effect, error) {
	did := bookkeeping()
	var errs []error
	var names []string
	for _, in := range c.Installed {
		if in.fileGone.Load() == nil {
			continue
		}
		forgot, err := g.forget(in.store, in.name)
		did, errs, names = did.and(forgot), append(errs, err), append(names, in.name)
	}
	took, err := g.takeIn(takenIn{Names: names})
	return did.and(took), errors.Join(append(errs, err)...)
}
