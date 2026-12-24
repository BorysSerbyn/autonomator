package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

var turnPoll = 500 * time.Millisecond

func (p *pipeline) takeTurn(ctx context.Context, c *appsClaimed, waiting func(reason string)) (release func(), err error) {
	told := ""
	for {
		release, err := p.claim(ctx, c)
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
		case <-time.After(turnPoll):
		}
	}
}

func (p *pipeline) claim(ctx context.Context, c *appsClaimed) (release func(), err error) {
	g, names := p.a.graph, c.apps()
	for _, name := range c.Use {
		if err := p.a.installShipped(ctx, name); err != nil {
			return nil, err
		}
	}
	if err := c.refused(g); err != nil {
		return nil, err
	}
	if err := p.readApps(ctx, names); err != nil {
		return nil, err
	}
	release = func() { _ = p.keptApps(context.WithoutCancel(ctx), &appsReleased{ID: c.ID, Apps: names}, names) }
	if err := p.keptApps(ctx, c, names); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func (p *pipeline) keptApps(ctx context.Context, c Mutation, names []string) error {
	g := p.a.graph
	if err := g.loop.applyThenRun(ctx, c); err != nil {
		return err
	}
	apps, err := g.externalApps(names)
	errs := []error{err}
	for _, e := range apps {
		if e.keeper.failed() {
			errs = append(errs, fmt.Errorf("%s: %s", e.name, e.keeper.LastRun().Reason))
		}
	}
	return errors.Join(append(errs, p.readApps(ctx, names))...)
}

func (p *pipeline) readApps(ctx context.Context, names []string) error {
	apps, err := p.a.graph.externalApps(names)
	if err != nil {
		return err
	}
	hooks := make([]*Hook, len(apps))
	for i, e := range apps {
		hooks[i] = e.checker
	}
	return p.runNowAndWait(ctx, hooks...)
}

func (p *pipeline) openApps(ctx context.Context, names ...string) error {
	c := newClaim("apps open")
	c.Use = names
	return p.opened(ctx, c)
}

func (p *pipeline) opened(ctx context.Context, c *appsClaimed) error {
	if len(c.Use) == 0 {
		return nil
	}
	release, err := p.claim(ctx, c)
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
