package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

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
	for _, e := range c.use {
		if err := g.app.installShipped(ctx, e.name); err != nil {
			return nil, err
		}
	}
	if err := c.refused(g); err != nil {
		return nil, err
	}
	if err := g.readApps(ctx, c.apps()); err != nil {
		return nil, err
	}
	if err := g.keptApps(ctx, c, c.apps()); err != nil {
		return nil, errors.Join(err, g.writer.apply(appsReleased{c}))
	}
	return func() { _ = g.keptApps(context.WithoutCancel(ctx), appsReleased{c}, c.apps()) }, nil
}

func (g *graph) keptApps(ctx context.Context, c Mutation, apps []*ExternalApp) error {
	if err := g.writer.applyAndAwait(ctx, c); err != nil {
		return err
	}
	var errs []error
	for _, e := range apps {
		if why := e.keeper.whyFailed(); why != "" {
			errs = append(errs, fmt.Errorf("%s: %s", e.name, why))
		}
	}
	return errors.Join(append(errs, g.readApps(ctx, apps))...)
}

func (g *graph) readApps(ctx context.Context, apps []*ExternalApp) error {
	hooks := make([]Hook, len(apps))
	for i, e := range apps {
		hooks[i] = e.checker
	}
	return g.run(ctx, hooks...)
}

func (g *graph) openApps(ctx context.Context, names ...string) error {
	for _, name := range names {
		if err := g.app.installShipped(ctx, name); err != nil {
			return err
		}
	}
	apps, err := g.externalApps(names)
	if err != nil {
		return err
	}
	release, err := g.claim(ctx, &appsClaimed{use: apps})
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
