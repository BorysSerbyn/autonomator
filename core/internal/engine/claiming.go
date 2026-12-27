package engine

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
)

var claimsMade atomic.Uint64

func newClaim(by string) *appsClaimed {
	return &appsClaimed{ID: by + "#" + strconv.FormatUint(claimsMade.Add(1), 10), By: by}
}

func (g *graph) takeTurn(ctx context.Context, c *appsClaimed, waiting func(reason string)) (release func(), err error) {
	if len(c.apps()) == 0 {
		return func() {}, nil
	}
	told := ""
	for {
		changed := g.writer.changes()
		release, err := g.claim(ctx, c)
		var busy appBusy
		if !errors.As(err, &busy) {
			return release, err
		}
		if busy.Error() != told {
			told = busy.Error()
			waiting(told)
		}
		select {
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		case <-changed:
		}
	}
}

func (g *graph) claim(ctx context.Context, c *appsClaimed) (release func(), err error) {
	names := c.apps()
	for _, name := range c.Use {
		if err := g.app.installShipped(ctx, name); err != nil {
			return nil, err
		}
	}
	if err := c.refused(g); err != nil {
		return nil, err
	}
	if err := g.readApps(ctx, names); err != nil {
		return nil, err
	}
	release = func() { _ = g.keptApps(context.WithoutCancel(ctx), &appsReleased{ID: c.ID, Apps: names}, names) }
	if err := g.keptApps(ctx, c, names); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func (g *graph) keptApps(ctx context.Context, c Mutation, names []string) error {
	if err := g.writer.applyAndAwait(ctx, c); err != nil {
		return err
	}
	apps, err := g.externalApps(names)
	errs := []error{err}
	for _, e := range apps {
		if e.keeper.failed() {
			errs = append(errs, fmt.Errorf("%s: %s", e.name, e.keeper.LastRun().Reason))
		}
	}
	return errors.Join(append(errs, g.readApps(ctx, names))...)
}

func (g *graph) readApps(ctx context.Context, names []string) error {
	apps, err := g.externalApps(names)
	if err != nil {
		return err
	}
	hooks := make([]Hook, len(apps))
	for i, e := range apps {
		hooks[i] = e.checker
	}
	return g.run(ctx, hooks...)
}

func (g *graph) openApps(ctx context.Context, names ...string) error {
	c := newClaim("apps open")
	c.Use = names
	return g.opened(ctx, c)
}

func (g *graph) opened(ctx context.Context, c *appsClaimed) error {
	if len(c.Use) == 0 {
		return nil
	}
	release, err := g.claim(ctx, c)
	var busy appBusy
	if errors.As(err, &busy) {
		return fmt.Errorf("%s is held closed by %s: it opens again when they're done", busy.App, strings.Join(busy.HeldBy, ", "))
	}
	if err != nil {
		return err
	}
	release()
	return nil
}
