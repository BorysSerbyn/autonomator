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

func (f *FromFile) toTakeIn() (string, bool) {
	there, looked := f.g.dataFolder().versionOf(f.store, f.name)
	return there, looked && f.differsFrom(there)
}

var templateOf func(o needsTrust, x Installation) (*installs.Record, error)

func takeOwnFile(o definedByFile) changing[definedByFile] {
	return func(_ context.Context, a *App, d dispatch.Due) (ownChange[definedByFile], error) {
		f := o.fromFile()
		was := f.taken.Load()
		there, _ := f.toTakeIn()
		x, why, again := a.graph.readOwnFile(f.store, f.name)
		if again {
			d.Again(readAgain)
		}
		from, err := installedFrom(o, x, why)
		return func(o definedByFile) (bool, error) {
			moved := o.take(x, why)
			if in, installed := o.(needsTrust); installed && from != nil {
				moved = in.installed().template.CompareAndSwap(nil, from) || moved
			}
			return o.fromFile().took(was, there, again) || moved, nil
		}, err
	}
}

func installedFrom(o definedByFile, x Definition, why *unloaded) (*installs.Record, error) {
	in, installed := o.(needsTrust)
	if installed && why != nil {
		why.contents, _ = contentsAt(why.path)
	}
	if !installed || x == nil || in.installed().template.Load() != nil {
		return nil, nil
	}
	return templateOf(in, x.(Installation))
}

func (g *graph) readOwnFile(s fileStore, name string) (x Definition, why *unloaded, again bool) {
	l, having := g.app.Layout, g.dataFolder().storesHaving(s, name)
	if !slices.Contains(having, s) {
		return nil, nil, false
	}
	path := s.file(l, name)
	if i := slices.IndexFunc(having, func(other fileStore) bool { return other != s }); i >= 0 {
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
	return nil, &unloaded{path: path, why: said.TextOf(err), source: string(source)}, unread != nil && !errors.Is(unread, fs.ErrNotExist)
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
		var takers []Hook
		for _, n := range all[takesWhatsItsOwn](g) {
			what, there := n.toTakeIn()
			if what = n.Key() + "\n" + what; there && !taken[what] {
				taken[what] = true
				takers = append(takers, n.tendedBy().taker)
			}
		}
		if len(takers) == 0 && (g.exists.Match() || ctx.Err() != nil) {
			return ctx.Err()
		}
		_ = g.run(ctx, takers...)
	}
}

func (g *graph) makeWhatShouldExist(ctx context.Context) error {
	return g.run(ctx, g.theApp().maker)
}

type fileWritten struct {
	unless func(g *graph) error
	write  func() error
	of     func(g *graph) hasAFile
	taken  func(g *graph) error
}

func (c *fileWritten) apply(g *graph) (effect, error) {
	if c.unless != nil {
		if err := c.unless(g); err != nil {
			return effect{}, err
		}
	}
	if err := c.write(); err != nil || c.of == nil {
		return effect{}, err
	}
	if of := c.of(g); of != nil && of.written() {
		return changed(of), nil
	}
	return effect{}, nil
}

func (a *App) writesFile(ctx context.Context, c *fileWritten) error {
	if err := a.graph.loop.apply(c); err != nil {
		return err
	}
	unsettled := a.graph.settle(ctx)
	_ = a.graph.checkWhatsDue(ctx)
	if err := c.taken(a.graph); err != nil {
		return fmt.Errorf("its file is written, but %w", cmp.Or(unsettled, err))
	}
	return nil
}

func (a *App) writesConfig(w func() error) error { return a.writesTheConfig(context.Background(), w) }

func (a *App) writesTheConfig(ctx context.Context, w func() error) error {
	return a.writesFile(ctx, &fileWritten{write: w, of: func(g *graph) hasAFile { return g.config() }, taken: func(g *graph) error {
		if _, there := g.config().toTakeIn(); there {
			return errors.New("the config couldn't be taken in")
		}
		return nil
	}})
}
