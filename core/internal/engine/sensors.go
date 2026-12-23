package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type kindCheck[T statustree.Node] struct {
	nodes func() []T
	check func(ctx context.Context, a *App, n T, scheduled bool) (Mutation, error)
}

const askedCheck = "check.asked"

func (gt *kindCheck[T]) sense(ctx context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
	scheduled, only := d.Occurrence.Origin() != occurrence.Manual, asked(d.Occurrence)
	nodes := slices.DeleteFunc(gt.nodes(), func(n T) bool { return only != nil && !slices.Contains(only, n.Name()) })
	slices.SortFunc(nodes, func(m, n T) int { return strings.Compare(m.Name(), n.Name()) })
	found, couldnt := make([]Mutation, len(nodes)), make([]string, len(nodes))
	var wg sync.WaitGroup
	for i, n := range nodes {
		wg.Go(func() {
			var err error
			if found[i], err = gt.check(ctx, a, n, scheduled); err != nil {
				couldnt[i] = strings.TrimPrefix(n.Name()+": ", ": ") + err.Error()
			}
		})
	}
	wg.Wait()
	found = slices.DeleteFunc(found, func(m Mutation) bool { return m == nil })
	if couldnt = slices.DeleteFunc(couldnt, func(s string) bool { return s == "" }); len(couldnt) > 0 {
		return found, errors.New(strings.Join(couldnt, "; "))
	}
	return found, nil
}

func asked(occ occurrence.Actual) []string {
	evs := occ.Observed()
	if len(evs) == 0 || len(evs) != occ.Len() {
		return nil
	}
	names := make([]string, len(evs))
	for i, ev := range evs {
		names[i] = ev.ID
	}
	return names
}

func readApp(ctx context.Context, a *App, o *ExternalApp, scheduled bool) (Mutation, error) {
	var running *bool
	if def, p := o.trustedDefinition(); p == nil && (!scheduled || o.watched(a)) {
		r, err := o.checks.Check(ctx, def.Definition)
		if err != nil {
			return nil, err
		}
		running = &r
	}
	return &appRead{Name: o.name, Running: running}, nil
}

func readDataFolder(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	n := a.graph.dataFolder()
	return []Mutation{foundOn(n, &n.reading, folderReading{migration: a.MigrationProblem(), leftAsIs: a.Layout.LeftAsIs(), setAside: a.Layout.setAsideKept(), secrets: a.SecretsProblems()})}, nil
}
