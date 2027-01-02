package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Deleted struct {
	Path string
	Text said.Text
}

func (c *Client) Delete(s fileStore, name string) (Deleted, error) {
	return requested[Deleted](context.Background(), c, &deleteAct{Store: s.Name(), Name: name}, io.Discard)
}

type deleteAct struct{ Store, Name string }

func (a *App) deleteHere(ctx context.Context, x deleteAct) (Deleted, error) {
	s := fileStoreNamed(x.Store)
	o, err := a.graph.deletable(s, x.Name)
	if err != nil {
		return Deleted{}, err
	}
	done := Deleted{Path: s.file(a.Layout, x.Name), Text: s.deleted(a, o)}
	gone, err := a.deletes(ctx, []definedByFile{o}, func(g *graph) error { _, err := g.deletable(s, x.Name); return err })
	if len(gone) == 0 {
		return Deleted{}, err
	}
	return done, err
}

func (a *App) deletes(ctx context.Context, all []definedByFile, unless func(g *graph) error) (gone []definedByFile, err error) {
	if len(all) == 0 {
		return nil, nil
	}
	var putBack []func() error
	putsBack := func(from int) (failed error) {
		for _, one := range putBack[from:] {
			failed = errors.Join(failed, one())
		}
		return failed
	}
	for _, o := range all {
		one, err := takeOutSecrets(a.Plugins.Secrets, secretKeysOf(o))
		if err != nil {
			return nil, errors.Join(fmt.Errorf("%s isn't deleted, as its secrets can't be: %w", o.Name(), err), putsBack(0))
		}
		putBack = append(putBack, one)
	}
	_, err = a.graph.heeds(ctx, &fileWritten{unless: unless, write: func() error {
		for _, o := range all {
			if err := o.fromFile().store.remove(a.Layout, o.Name()); err != nil {
				return err
			}
			gone = append(gone, o)
		}
		return nil
	}})
	err = errors.Join(err, putsBack(len(gone)))
	if len(gone) == 0 {
		return nil, err
	}
	unsettled := a.graph.settle(ctx)
	for _, o := range gone {
		err = errors.Join(err, a.forgets(o, unsettled))
	}
	return gone, err
}

func (a *App) forgets(o definedByFile, unsettled error) error {
	s := o.fromFile().store
	path := s.file(a.Layout, o.Name())
	if a.graph.fromFileAt(s, o.Name()) != nil {
		return fmt.Errorf("deleted %s, but it couldn't be taken in: %w", path, cmp.Or(unsettled, errors.New("it's still there")))
	}
	if o, keeps := o.(savedFromFile); keeps {
		if err := a.change(&forgotten{o}); err != nil {
			return fmt.Errorf("deleted %s, but not all it kept: %w", path, err)
		}
	}
	return nil
}

type forgotten struct{ of savedFromFile }

type waitedOn interface{ letsGoOfWhatWaitsOnIt() askedChanges }

func (c *forgotten) asks(g *graph) (askedChanges, error) {
	var each askedChanges
	if g.thingAt(c.of.Key()) == thing(c.of) {
		each = append(each, askedOf(c.of, holdNothing)...)
	}
	if asker, asks := c.of.(keepsWaitingNotices); asks {
		waited := asker.waitingNotices().ids()
		each = append(each, askedOf(g.notifyTool(), func(w looper.Write, n *notifyTool) error {
			if hasFile(c.of) {
				return nil
			}
			return n.drops(w, waited...)
		})...)
	}
	if is, may := c.of.(waitedOn); may {
		each = append(each, is.letsGoOfWhatWaitsOnIt()...)
	}
	return each, nil
}

func (g *graph) deletable(s fileStore, name string) (definedByFile, error) {
	o := g.fromFileAt(s, name)
	if o == nil {
		return nil, g.missing(s, name)
	}
	if err := cannotGoNow(o); err != nil {
		return nil, err
	}
	return o, s.inUse(g, name)
}

func (g *graph) canAllGo(all []definedByFile) error {
	for _, o := range all {
		if !hasFile(o) {
			return fmt.Errorf("the %s has just been deleted: try again", calledByKey(o.Key()))
		}
		if err := cannotGoNow(o); err != nil {
			return err
		}
		if by := g.usersOf(o, all); len(by) > 0 {
			return usedBy(o, by)
		}
	}
	return nil
}

func cannotGoNow(o definedByFile) error {
	for _, why := range whyNotDeletable {
		if err := why(o); err != nil {
			return err
		}
	}
	return nil
}

var whyNotDeletable []func(o definedByFile) error
