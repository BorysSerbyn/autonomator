package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const readAgain = time.Minute

type takesWhatsItsOwn interface {
	thing
	untaken() (what string, by *Hook)
}

type fileTaken struct {
	version string
	again   bool
}

func (in *Installed) hasRead() bool { return in.taken.Load() != nil }

func (in *Installed) untaken() (string, *Hook) {
	there, looked := in.g.dataFolder().versionOf(in.store, in.name)
	if was := in.taken.Load(); !looked || was != nil && !was.again && was.version == there {
		return "", nil
	}
	return there, in.taker
}

func takeOwnFile(o UserDefined) changing[UserDefined] {
	return func(_ context.Context, a *App, d dispatch.Due) (ownChange[UserDefined], error) {
		in := o.installed()
		there, by := in.untaken()
		if by == nil {
			return nil, nil
		}
		x, why, again := a.graph.readOwnFile(in.store, in.name)
		if again {
			d.Again(readAgain)
		}
		return func(o UserDefined) (bool, error) {
			first := o.installed().taken.Swap(&fileTaken{version: there, again: again}) == nil
			return o.take(x, why) || first, nil
		}, nil
	}
}

func (g *graph) readOwnFile(s Store, name string) (x Installation, why *unloaded, again bool) {
	l, having := g.app.Layout, g.dataFolder().storesHaving(name)
	if !slices.Contains(having, s) {
		return nil, nil, false
	}
	path := s.file(l, name)
	if i := slices.IndexFunc(having, func(other Store) bool { return other != s }); i >= 0 {
		taken := having[i].section()
		if x, err := having[i].read(l, name); err == nil {
			taken = x.Section()
		}
		return nil, &unloaded{path: path, why: said.F("a %s named %q already exists: delete one (neither runs until then)", said.NounOf(taken), name)}, false
	}
	x, err := s.read(l, name)
	if err == nil {
		return x, nil, false
	}
	source, unread := os.ReadFile(path)
	contents, _ := contentsAt(path)
	return nil, &unloaded{path: path, why: said.TextOf(err), source: string(source), contents: contents}, unread != nil && !errors.Is(unread, fs.ErrNotExist)
}

func (g *graph) settle(ctx context.Context) error {
	if err := g.makeWhatShouldExist(ctx); err != nil {
		return err
	}
	unlooked := g.run(ctx, g.dataFolder().looker)
	taken := map[string]bool{}
	for {
		if err := g.makeWhatShouldExist(ctx); err != nil {
			return errors.Join(unlooked, err)
		}
		var hooks []*Hook
		for _, n := range all[takesWhatsItsOwn](g) {
			what, by := n.untaken()
			if what = n.Key() + "\n" + what; by != nil && !taken[what] {
				taken[what], hooks = true, append(hooks, by)
			}
		}
		if len(hooks) == 0 {
			return errors.Join(unlooked, ctx.Err())
		}
		_ = g.run(ctx, hooks...)
	}
}

func (g *graph) makeWhatShouldExist(ctx context.Context) error {
	if g.node.exists.Matches(g.node) {
		return nil
	}
	return g.run(ctx, g.node.maker)
}

func (g *graph) run(ctx context.Context, hooks ...*Hook) error {
	g.loop.mu.Lock()
	running := g.loop.running
	g.loop.mu.Unlock()
	if running != nil {
		return running(ctx, hooks...)
	}
	var errs []error
	for _, h := range hooks {
		errs = append(errs, g.runOwn(ctx, h, byHandNow(h)))
	}
	return errors.Join(errs...)
}

func (g *graph) takeInNow(ctx context.Context, name string) error {
	err := g.settle(ctx)
	if o, ok := g.installedOwner(name).(needing); ok {
		err = cmp.Or(err, g.unready(o.needs()))
	}
	return err
}

type fileWritten struct {
	unless func(g *graph) error
	write  func() error
}

func (c *fileWritten) apply(g *graph) (effect, error) {
	if c.unless != nil {
		if err := c.unless(g); err != nil {
			return effect{}, err
		}
	}
	return effect{}, c.write()
}

func (a *App) writesFile(ctx context.Context, c *fileWritten) error {
	if a.graph == nil {
		return errors.New("only the daemon writes your files")
	}
	if err := a.graph.loop.apply(c); err != nil {
		return err
	}
	if err := a.graph.settle(ctx); err != nil {
		return fmt.Errorf("it's written, but not all of it could be taken in: %w", err)
	}
	return nil
}

func (a *App) writesConfig(w func() error) error {
	return a.writesFile(context.Background(), &fileWritten{write: w})
}
