package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type PageReview struct {
	product.Page
	Installed bool               `json:"installed"`
	Adds      []string           `json:"adds,omitempty"`
	Kept      []KeptInstalled    `json:"kept,omitempty"`
	There     []string           `json:"there,omitempty"`
	Things    []DependencyFacts  `json:"things"`
	Unmet     []runstatus.Reason `json:"unmet,omitempty"`
	Shown     string             `json:"shown"`
}

type pageReviewed struct {
	PageReview
	ready     allPrepared
	approvals map[string]trust.Approval
	itself    []*statustree.Status
	below     []*statustree.Status
	lacks     []problem.Problem
}

type pageReviewAct struct{ ID string }

func (c *Client) ReviewPage(ctx context.Context, id string, log io.Writer) (PageReview, error) {
	return requested[PageReview](ctx, c, &pageReviewAct{id}, log)
}

func (a *App) reviewPageAnew(ctx context.Context, id string, log io.Writer) (PageReview, error) {
	if _, err := optionalPage(id); err != nil {
		return PageReview{}, err
	}
	if err := os.RemoveAll(a.Layout.BuiltForReview(id)); err != nil {
		return PageReview{}, err
	}
	r, err := a.reviewPage(ctx, id, log)
	defer r.ready.unstage()
	return r.PageReview, err
}

func (a *App) reviewPage(ctx context.Context, id string, log io.Writer) (r pageReviewed, err error) {
	p, err := optionalPage(id)
	if err != nil {
		return r, err
	}
	_ = a.graph.settle(ctx)
	installed, unread := a.graph.config().read().installedPages()
	plan, err := a.planPage(p)
	r = pageReviewed{approvals: map[string]trust.Approval{}}
	r.PageReview = PageReview{Page: p, Installed: slices.Contains(installed, id), Kept: plan.kept, Things: []DependencyFacts{}}
	if err = cmp.Or(unread, err, plan.blocked); err == nil {
		r.ready, err = a.prepareAll(ctx, plan.adds, log)
	}
	if err == nil {
		for _, k := range plan.kept {
			a.reviewKept(ctx, &r, k)
		}
		err = a.reviewComing(ctx, &r)
	}
	if err != nil {
		return r, fmt.Errorf("%s can't be installed: %w", p.Title, err)
	}
	all := slices.Clone(r.Things)
	r.Things = slices.DeleteFunc(r.Things, func(d DependencyFacts) bool { return slices.ContainsFunc(all, d.isTrustedWith) })
	for _, key := range slices.Sorted(maps.Keys(r.approvals)) {
		if called := calledByKey(key); !slices.Contains(r.Adds, called) {
			r.There = append(r.There, called)
		}
	}
	r.Unmet = problem.Reasons(r.stillUnmet())
	raw, err := json.Marshal(r.approvals)
	r.Shown = programs.ChecksumText(string(raw))
	return r, err
}

func (d DependencyFacts) isTrustedWith(user DependencyFacts) bool {
	return user.Automation != nil && slices.ContainsFunc(user.Automation.Dependencies, func(row DependencyFacts) bool {
		return row.TrustedToo && row.Name == d.Name && row.Called == d.Called
	})
}

func (r *pageReviewed) shows(key string, approval trust.Approval, is DependencyFacts) {
	is.TrustedToo = true
	r.approvals[key], r.Things = approval.Normalized(), append(r.Things, is)
}

func (r *pageReviewed) stillUnmet() []problem.Problem {
	left := slices.Concat(r.lacks, problem.Without(statustree.AllRed(r.below...), statustree.Untrusted(r.below...)))
	for _, s := range statustree.Paused(slices.Concat(r.itself, r.below)...) {
		if _, turnedOn := r.approvals[s.Of.Key()]; turnedOn {
			left = problem.Without(left, []problem.Problem{*s.Paused})
		} else {
			left = append(left, *s.Paused)
		}
	}
	return problem.EachOnce(left)
}

func (a *App) reviewKept(ctx context.Context, r *pageReviewed, k KeptInstalled) {
	kept, is := a.graph.exists.At(k.id).(needsTrust)
	if !is {
		return
	}
	r.itself, r.below = append(r.itself, statusNow(kept)), append(r.below, statusesBelow(kept)...)
	for _, o := range append([]needsTrust{kept}, trustedWith(needsBelow(kept))...) {
		rv := reviewOf(o)
		if _, shown := r.approvals[o.Key()]; shown || rv.Why.IsZero() {
			continue
		}
		says := whatItSays(o.(Dependency))
		if def, is := o.defined().(*automationDefinition); is {
			v := *says.Automation
			v.Changes = rv.Changes
			a.inspect(ctx, def, &v)
			says.Automation = &v
		}
		r.shows(o.Key(), rv.Approval, says)
	}
}

func (a *App) reviewComing(ctx context.Context, r *pageReviewed) error {
	coming, statuses := map[string]*described{}, map[string]*statustree.Status{}
	for _, p := range r.ready {
		x, err := p.comes(a)
		if err != nil {
			return p.failed(err)
		}
		approval, err := x.approved()
		if err != nil {
			return p.failed(err)
		}
		var needs []dependsOn
		var below []*statustree.Status
		for _, l := range x.needs {
			of, is := coming[l.To], statuses[l.To]
			if there, exists := a.graph.exists.At(l.To).(Dependency); exists && of == nil {
				of, is = evaluating.Now(there.(thing).tendedBy().description), statusNow(there)
				r.below = append(r.below, is)
			}
			if of != nil {
				needs, below = append(needs, dependsOn{of, l.Off}), append(below, is)
			}
		}
		is := x.status(below)
		of := is.Of.(Dependency)
		says := x.says(ctx, is, needs)
		says.Name, says.Called = of.Name(), of.called()
		coming[p.id()], statuses[p.id()] = &described{of, says, needs}, is
		r.lacks, r.Adds = append(r.lacks, x.lacks...), append(r.Adds, calledByKey(p.id()))
		r.shows(p.id(), approval, says)
	}
	return nil
}

func (p *prepared) comes(a *App) (coming, error) {
	x := p.prompt
	if p.Folder() {
		var err error
		if x, err = storeNamed(p.x.Store).parse(p.as, p.x.From, []byte(p.x.Text)); err != nil {
			return coming{}, err
		}
	}
	placed, err := x.placed(a.Layout, p.x.Staged)
	if err != nil {
		return coming{}, err
	}
	return placed.coming(a), nil
}

func (a *App) installPageHere(ctx context.Context, id, shown string, log io.Writer) (PageChanged, error) {
	r, err := a.reviewPage(ctx, id, log)
	defer r.ready.unstage()
	switch {
	case err != nil:
		return PageChanged{}, err
	case r.Shown != shown:
		return PageChanged{}, fmt.Errorf("%s isn't installed: what it comes with isn't what you were shown, so review it again", r.Title)
	}
	if err = a.pageIsInstalled(ctx, id, true); err == nil {
		_, err = a.takeIn(ctx, r.ready, r.approvals, true)
	}
	if err != nil {
		return PageChanged{}, errors.Join(fmt.Errorf("%s isn't installed: %w", r.Title, err), a.pageIsInstalled(context.WithoutCancel(ctx), id, r.Installed))
	}
	_ = os.RemoveAll(a.Layout.BuiltForReview(id))
	done := PageChanged{ID: id, Added: r.Adds, Trusted: r.There, Kept: r.Kept}
	var unmet []problem.Problem
	for _, key := range slices.Sorted(maps.Keys(r.approvals)) {
		if n, is := a.graph.exists.At(key).(*automation); is {
			var not wontStart
			if errors.As(n.canStart(ctx, onlyLooks), &not) {
				unmet = append(unmet, not.because...)
			}
		}
	}
	done.Unmet = problem.Reasons(problem.EachOnce(unmet))
	return done, nil
}
