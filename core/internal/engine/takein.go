package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (f *FromFile) toTakeIn() (string, bool) {
	there, looked := f.isOnDisk()
	return there, looked && f.differsFrom(there)
}

func (f *FromFile) isOnDisk() (version string, looked bool) {
	return f.g.dataFolder().versionOf(f.store, f.name)
}

var templateOf func(g *graph, o needsTrust, x Installation) (*installs.Record, error)

func takeOwnFile(o definedByFile) looper.Deciding[definedByFile] {
	return func(on looper.Turn) (looper.Change[definedByFile], error) {
		f := o.fromFile()
		writes := f.written()
		there, _ := f.toTakeIn()
		x, why, again := f.g.readOwnFile(f.store, f.name)
		if again {
			on.Again(readAgain)
		}
		from, err := installedFrom(o, x, why)
		return func(w looper.Write, o definedByFile) error {
			o.take(w, x, why)
			if in, installed := o.(needsTrust); installed && from != nil && in.installed().template.Load() == nil {
				in.installed().template.Store(w, from)
			}
			o.fromFile().took(w, there, writes, again)
			return nil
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
	return templateOf(o.fromFile().g, in, x.(Installation))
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
	if err := g.OnceBuilt(ctx); err != nil {
		return err
	}
	return errors.Join(g.followsForAMinute(ctx, itsFiles.to(g.dataFolder())), g.OnceBuilt(ctx))
}

type fileWritten struct {
	unless func(g *graph) error
	write  func() error
	of     func(g *graph) hasAFile
	taken  func(g *graph) error
}

func (c *fileWritten) asks(g *graph) ([]*askedChange, error) {
	if c.of != nil {
		if of := c.of(g); of != nil {
			return asksOf(of, nil, func(w looper.Write, of hasAFile) error {
				err := c.writes(g)
				if err == nil {
					of.rewrote(w)
				}
				return err
			})
		}
	}
	return asksOf(g.dataFolder(), nil, func(looper.Write, *dataFolder) error { return c.writes(g) })
}

func (c *fileWritten) writes(g *graph) error {
	if c.unless != nil {
		if err := c.unless(g); err != nil {
			return err
		}
	}
	return c.write()
}

func (a *App) writesFile(ctx context.Context, c *fileWritten) error {
	heeded, err := a.graph.heeds(ctx, c)
	if err != nil {
		return err
	}
	unsettled := errors.Join(heeded(ctx), a.graph.settle(ctx))
	_ = a.graph.readsWhatsOutdated(ctx)
	if err := c.taken(a.graph); err != nil {
		return writtenAnyway{fmt.Errorf("its file is written, but %w", cmp.Or(unsettled, err))}
	}
	return nil
}

type writtenAnyway struct{ error }

func (w writtenAnyway) Unwrap() error { return w.error }

func (a *App) writesConfig(w func() error) error { return a.writesTheConfig(context.Background(), w) }

func (a *App) writesTheConfig(ctx context.Context, w func() error) error {
	return a.writesFile(ctx, &fileWritten{write: w, of: func(g *graph) hasAFile { return g.config() }, taken: func(g *graph) error {
		if _, there := g.config().toTakeIn(); there {
			return errors.New("the config couldn't be taken in")
		}
		return nil
	}})
}

func (g *graph) fileOf(n hasAFile) looper.FromState {
	return looper.Covers(n, looper.ChangeToIts(n, "its file, or what the app wrote of it").ShownAsOf(&dataFolder{}), looper.ChangeToWhatIts(n, n.itsWrites()), looper.ChangeToIts(&dataFolder{}, whichAreUnread), looper.ChangeToIts(&dataFolder{}, theFileOf+n.Name()))
}
