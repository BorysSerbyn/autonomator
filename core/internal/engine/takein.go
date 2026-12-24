package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (in *Installed) untaken() (string, bool) {
	there, looked := in.g.dataFolder().versionOf(in.store, in.name)
	was := in.taken.Load()
	return there, looked && (was == nil || was.again || was.version != there)
}

var templateOf func(a *App, o UserDefined) (*installs.Record, error)

func takeOwnFile(o UserDefined) changing[UserDefined] {
	return func(_ context.Context, a *App, d dispatch.Due) (ownChange[UserDefined], error) {
		in := o.installed()
		there, _ := in.untaken()
		x, why, again := a.graph.readOwnFile(in.store, in.name)
		if again {
			d.Again(readAgain)
		}
		return func(o UserDefined) (bool, error) {
			in, moved := o.installed(), o.take(x, why)
			var err error
			if x != nil && in.template.Load() == nil {
				var from *installs.Record
				from, err = templateOf(a, o)
				moved = in.template.Swap(from) != from || moved
			}
			return in.taken.Swap(&fileTaken{version: there, again: again}) == nil || moved, err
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
	return errors.Join(g.run(ctx, g.dataFolder().looker), g.takeAll(ctx))
}

func (g *graph) takeAll(ctx context.Context) error {
	taken := map[string]bool{}
	for {
		if err := g.makeWhatShouldExist(ctx); err != nil {
			return err
		}
		var takers []*Hook
		for _, n := range all[takesWhatsItsOwn](g) {
			what, there := n.untaken()
			if what = n.Key() + "\n" + what; there && !taken[what] {
				taken[what] = true
				takers = append(takers, slices.DeleteFunc(n.ownHooks(), func(h *Hook) bool { return !h.takes })...)
			}
		}
		if len(takers) == 0 {
			return ctx.Err()
		}
		_ = g.run(ctx, takers...)
	}
}

func (g *graph) makeWhatShouldExist(ctx context.Context) error {
	if g.exists.Match() {
		return nil
	}
	return g.run(ctx, g.theApp().maker)
}

func (g *graph) run(ctx context.Context, hooks ...*Hook) error {
	g.loop.mu.Lock()
	running := g.loop.running
	g.loop.mu.Unlock()
	dues := byHandNow(hooks)
	if running != nil {
		return running(ctx, dues)
	}
	var errs []error
	for i, h := range hooks {
		errs = append(errs, g.runOwn(ctx, h, dues[i]))
	}
	return errors.Join(errs...)
}

func (g *graph) takeInNow(ctx context.Context, name string) error {
	_ = g.settle(ctx)
	if o, ok := g.installedOwner(name).(needing); ok && ctx.Err() == nil {
		return g.unready(o.needs())
	}
	return ctx.Err()
}

type fileWritten struct {
	unless func(g *graph) error
	write  func() error
	taken  func(g *graph) error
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
	unsettled := a.graph.settle(ctx)
	if err := c.taken(a.graph); err != nil {
		return fmt.Errorf("its file is written, but %w", cmp.Or(unsettled, err))
	}
	return nil
}

func (a *App) writesConfig(w func() error) error { return a.writesTheConfig(context.Background(), w) }

func (a *App) writesTheConfig(ctx context.Context, w func() error) error {
	return a.writesFile(ctx, &fileWritten{write: w, taken: func(g *graph) error {
		if _, there := g.config().untaken(); there {
			return errors.New("the config couldn't be taken in")
		}
		return nil
	}})
}
