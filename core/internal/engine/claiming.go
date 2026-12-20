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
	if err := g.loop.apply(c); err != nil {
		return nil, err
	}
	release = func() {
		ctx := context.WithoutCancel(ctx)
		if err := g.loop.apply(&appsReleased{ID: c.ID, Apps: names}); err != nil {
			logf("apps: %s: %v", c.By, err)
		}
		_ = p.keepApps(ctx, names)
	}
	if err := p.keepApps(ctx, names); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func (p *pipeline) keepApps(ctx context.Context, names []string) error {
	var errs []error
	for _, name := range names {
		if err := p.runNowAndWait(ctx, p.a.graph.externalApp(name).keeping()); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	return errors.Join(append(errs, p.readApps(ctx, names))...)
}

func (p *pipeline) readApps(ctx context.Context, names []string) error {
	return p.askNowAndWait(ctx, p.a.graph.hook(checkingApps), names)
}

func (p *pipeline) openApps(ctx context.Context, names ...string) error {
	c := newClaim("apps open")
	c.Use = names
	return p.opened(ctx, c)
}

func (p *pipeline) openPluginApps(ctx context.Context, plugin string) error {
	pl, _ := known(p.a.graph, &Plugin{name: plugin})
	c := newClaim("plugin " + plugin)
	for _, n := range needsBelow(pl) {
		if !n.off {
			n.to.claim(c, false)
		}
	}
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
