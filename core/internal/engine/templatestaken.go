package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type fromTemplate struct {
	templates.Template
	as       string
	values   map[string]string
	replaces *installs.Record
	page     string
	builtIn  string
}

func (f fromTemplate) id() string { return formStore(f.Template).key(f.as) }

func (f fromTemplate) failed(err error) error {
	doing := "installing"
	if f.replaces != nil {
		doing = "updating"
	}
	return fmt.Errorf("%s the %s %s (%s): %w", doing, f.Kind, f.as, f.ID, err)
}

type prepared struct {
	fromTemplate
	x         defineAct
	prompt    Installation
	was       Installation
	wasStaged string
	trusted   bool
	tmp       string
}

type triedFirst interface {
	tried(ctx context.Context, a *App, staged string, log io.Writer) error
}

func (a *App) takeFromTemplates(ctx context.Context, all []fromTemplate, log io.Writer) (*templatesTaken, error) {
	ready, err := a.prepareAll(ctx, all, log)
	defer ready.unstage()
	if err != nil {
		return nil, err
	}
	taken := &templatesTaken{Approvals: map[string]trust.Approval{}}
	return taken, a.takeIn(ctx, ready, taken)
}

type allPrepared []*prepared

func (all allPrepared) unstage() {
	for _, p := range all {
		p.x.unstage()
		_ = os.RemoveAll(p.wasStaged)
		_ = os.RemoveAll(p.tmp)
	}
}

func (a *App) prepareAll(ctx context.Context, all []fromTemplate, log io.Writer) (ready allPrepared, err error) {
	for _, f := range all {
		p := &prepared{fromTemplate: f}
		ready = append(ready, p)
		if err := a.prepare(ctx, p, log); err != nil {
			return ready, f.failed(err)
		}
	}
	return ready, nil
}

func (a *App) takeIn(ctx context.Context, ready allPrepared, taken *templatesTaken) error {
	taken.Records, taken.Chosen = map[string]installs.Record{}, map[string]map[string]string{}
	var there []*prepared
	for _, p := range ready {
		err := a.putIn(ctx, p)
		if err == nil || errors.As(err, new(writtenAnyway)) {
			there = append(there, p)
		}
		if err == nil {
			err = a.notes(p, taken)
		}
		if err != nil {
			return errors.Join(p.failed(err), a.takeBack(ctx, there))
		}
	}
	taken.At = time.Now()
	heeded, err := a.listsAndTakes(ctx, taken)
	if err != nil {
		return errors.Join(err, a.takeBack(ctx, there))
	}
	for _, of := range []iter.Seq[string]{maps.Keys(taken.Records), maps.Keys(taken.Approvals)} {
		for key := range of {
			_ = a.graph.saveState(key)
		}
	}
	_ = heeded(context.WithoutCancel(ctx))
	_ = a.graph.readsWhatsOutdated(ctx)
	return nil
}

func (a *App) listsAndTakes(ctx context.Context, taken *templatesTaken) (settled func(context.Context) error, err error) {
	if taken.Page == "" {
		return a.graph.heeds(ctx, taken)
	}
	if err := a.writesTheConfig(ctx, a.listsPage(taken.Page, true)); err != nil && !errors.As(err, new(writtenAnyway)) {
		return nil, err
	}
	if settled, err = a.graph.heeds(ctx, taken); err != nil {
		err = errors.Join(err, a.isntListed(context.WithoutCancel(ctx), taken.Page))
	}
	return settled, err
}

func (a *App) prepare(ctx context.Context, p *prepared, log io.Writer) (err error) {
	s := formStore(p.Template)
	if p.replaces != nil {
		o, err := a.graph.installedAs(p.id())
		if err != nil {
			return err
		}
		if p.was = o.defined(); p.was == nil {
			return o.fromFile().notLoading(false).Err()
		}
		if p.wasStaged, err = p.was.stage(a.Layout); err != nil {
			return err
		}
		p.trusted = reviewOf(o).Trusted
	}
	if !p.Folder() {
		if err := prompts.RequireOutcome(p.Prompt); err != nil {
			return err
		}
		for _, param := range p.Params {
			if v, ok := p.values[param.Name]; ok {
				if _, err := param.Setting(automations.Key(p.as, "")).Parse(v); err != nil {
					return err
				}
			}
		}
		src, err := os.ReadFile(p.Path)
		if err == nil {
			p.prompt, err = promptOf(p.Template, p.as, src)
		}
		return err
	}
	p.x = defineAct{Store: s.Name(), Name: p.as, howDefined: howDefined{Replace: p.replaces != nil, Unapproved: true}}
	if p.x.From, err = p.staged(ctx, log); err != nil {
		return err
	}
	if err := p.x.readFrom(a.Layout, s); err != nil {
		return err
	}
	parsed, err := s.parse(p.as, p.x.From, []byte(p.x.Text))
	if err != nil {
		return err
	}
	if first, is := parsed.(triedFirst); is && p.trusted {
		return first.tried(ctx, a, p.x.Staged, log)
	}
	return nil
}

func (p *prepared) staged(ctx context.Context, log io.Writer) (from string, err error) {
	if p.builtIn == "" || p.Build == nil {
		if p.tmp, err = os.MkdirTemp("", "template-"); err != nil {
			return "", err
		}
		return p.Stage(ctx, p.values, p.tmp, log)
	}
	built := filepath.Join(p.builtIn, strings.TrimPrefix(p.Hash, templates.HashOf("")))
	if _, err := os.Stat(built); err != nil {
		if err := os.MkdirAll(p.builtIn, 0o700); err != nil {
			return "", err
		}
		if p.tmp, err = os.MkdirTemp(p.builtIn, "building-"); err != nil {
			return "", err
		}
		if _, err := p.Stage(ctx, p.values, p.tmp, log); err != nil {
			return "", err
		}
		if err := os.Rename(p.tmp, built); err != nil {
			return "", err
		}
	}
	return p.StagedIn(built), nil
}

func (a *App) putIn(ctx context.Context, p *prepared) (err error) {
	if p.Folder() {
		_, err = a.defineHere(ctx, p.x, io.Discard)
	} else {
		_, err = a.written(ctx, p.prompt, "", p.replaces != nil)
	}
	return err
}

func (a *App) notes(p *prepared, taken *templatesTaken) error {
	id := p.id()
	o, err := a.graph.installedAs(id)
	if err != nil {
		return err
	}
	rec := installs.Record{Template: p.ID, Version: p.Version, Hash: p.Hash, Page: p.page}
	if rec.Installed, err = a.installedHash(id); err != nil {
		return err
	}
	mine := map[string]string{}
	for _, param := range p.Params {
		if v, ok := p.values[param.Name]; ok {
			mine[param.Name] = v
		}
	}
	if p.Folder() {
		rec.Values = mine
	} else {
		taken.Chosen[p.as] = mine
	}
	if p.trusted {
		taken.Approvals[id] = reviewOf(o).Approval
	}
	taken.Records[id] = rec
	return nil
}

func (a *App) takeBack(ctx context.Context, put []*prepared) error {
	ctx = context.WithoutCancel(ctx)
	_ = a.graph.settle(ctx)
	var errs []error
	for _, p := range slices.Backward(put) {
		var err error
		if p.was == nil {
			_, err = a.deleteHere(ctx, deleteAct{Store: formStore(p.Template).Name(), Name: p.as})
		} else {
			err = a.putBack(ctx, p)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("the %s %s couldn't be put back as it was: %w", p.Kind, p.as, err))
		}
	}
	return errors.Join(errs...)
}

func (a *App) putBack(ctx context.Context, p *prepared) error {
	if _, err := a.written(ctx, p.was, p.wasStaged, true); err != nil {
		return err
	}
	o, err := a.graph.installedAs(p.id())
	if err != nil {
		return err
	}
	if rec := o.installed().template.Load(); rec == nil || reflect.DeepEqual(*rec, *p.replaces) {
		return nil
	}
	return a.change(&installRecorded{ID: p.id(), Record: *p.replaces})
}

type templatesTaken struct {
	Approvals map[string]trust.Approval
	TurnOn    []string
	Page      string
	Records   map[string]installs.Record
	Chosen    map[string]map[string]string
	At        time.Time
}

func (c *templatesTaken) asks(g *graph) (each []*askedChange, err error) {
	for id, rec := range c.Records {
		recorded, err := (&installRecorded{id, rec}).asks(g)
		if err != nil {
			return nil, err
		}
		each = append(each, recorded...)
	}
	for name, values := range c.Chosen {
		n, err := g.configurable(name)
		if err != nil {
			return nil, err
		}
		each = append(each, askedOf(n, func(w looper.Write, n configurable) error {
			n.choose(w, func(chosen map[string]string) {
				for param, v := range values {
					chosen[paramSetting+param] = v
				}
			})
			return nil
		}))
	}
	trusts, err := (&trusted{c.Approvals, c.At}).asks(g)
	return slices.Concat(each, trusts, g.turnsAll(c.TurnOn, true)), err
}

const paramSetting = "params."
