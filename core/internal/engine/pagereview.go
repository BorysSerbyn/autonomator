package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type PageReview struct {
	product.Page
	Installed bool               `json:"installed"`
	Adds      []string           `json:"adds,omitempty"`
	Kept      []KeptInstalled    `json:"kept,omitempty"`
	There     []string           `json:"there,omitempty"`
	Paused    []string           `json:"paused,omitempty"`
	Things    []DependencyFacts  `json:"things"`
	Unmet     []runstatus.Reason `json:"unmet,omitempty"`
	Shown     string             `json:"shown"`
}

type pageReviewed struct {
	PageReview
	ready     allPrepared
	approvals map[string]trust.Approval
	turnsOn   []string
	puts      map[string]string
	itself    []*statustree.Status
	below     []*statustree.Status
	lacks     []problem.Problem
}

type pageReviewAct struct{ ID string }

type pageDeclinedAct struct{ ID string }

func (c *Client) ReviewPage(ctx context.Context, id string, log io.Writer) (PageReview, error) {
	return requested[PageReview](ctx, c, &pageReviewAct{id}, log)
}

func (c *Client) DeclinePage(ctx context.Context, id string) error {
	_, err := requested[struct{}](ctx, c, &pageDeclinedAct{id}, io.Discard)
	return err
}

func (a *App) waitsItsTurn(ctx context.Context) (done func(), err error) {
	a.pages.Lock()
	if err := ctx.Err(); err != nil {
		a.pages.Unlock()
		return nil, err
	}
	return a.pages.Unlock, nil
}

func (a *App) declinePageHere(ctx context.Context, id string) error {
	if _, err := optionalPage(id); err != nil {
		return err
	}
	done, err := a.waitsItsTurn(ctx)
	if err != nil {
		return err
	}
	defer done()
	return os.RemoveAll(a.Layout.BuiltForReview(id))
}

func (a *App) reviewPageAnew(ctx context.Context, id string, log io.Writer) (PageReview, error) {
	if _, err := optionalPage(id); err != nil {
		return PageReview{}, err
	}
	done, err := a.waitsItsTurn(ctx)
	if err != nil {
		return PageReview{}, err
	}
	defer done()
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
		switch called := calledByKey(key); {
		case slices.Contains(r.Adds, called):
		case slices.Contains(r.turnsOn, key):
			r.There = append(r.There, called)
		default:
			r.Paused = append(r.Paused, called)
		}
	}
	r.Unmet = problem.Reasons(r.stillUnmet())
	r.puts = map[string]string{}
	for _, p := range r.ready {
		if r.puts[p.id()], err = p.puts(a.Layout); err != nil {
			return r, err
		}
	}
	r.Shown, err = a.markOf(r)
	return r, err
}

type marked struct {
	product.Page
	Kept      []KeptInstalled
	TurnsOn   []string
	Approvals map[string]trust.Approval
	Contents  map[string][]string
	Chosen    map[string]map[string]string
	Models    map[string][]string
}

func (a *App) markOf(r pageReviewed) (string, error) {
	is := marked{Page: r.Page, Kept: r.Kept, TurnsOn: slices.Sorted(slices.Values(r.turnsOn)), Approvals: r.approvals,
		Contents: map[string][]string{}, Chosen: map[string]map[string]string{}, Models: map[string][]string{}}
	for _, d := range r.Things {
		if d.Automation != nil && d.Automation.LLMProviders != nil {
			for _, p := range d.Automation.LLMProviders.Each {
				is.Models[d.Name] = append(is.Models[d.Name], p.Name, cmp.Or(p.Model, p.DefaultModel), p.Effort)
			}
		}
	}
	for key := range r.approvals {
		if n, automated := a.graph.thingAt(key).(*automation); automated {
			is.Chosen[key] = n.chosen()
		}
		if o, there := a.graph.thingAt(key).(needsTrust); there && hasFile(o) {
			is.Contents[key] = []string{contentsOf(o.defined())}
		}
	}
	for _, p := range r.ready {
		is.Contents[p.id()] = []string{p.Hash, r.puts[p.id()]}
	}
	raw, err := json.Marshal(is)
	return programs.ChecksumText(string(raw)), err
}

func (p *prepared) puts(l Layout) (hash string, err error) {
	x := p.prompt
	if p.Folder() {
		if x, err = formStore(p.Template).parse(p.as, p.x.From, []byte(p.x.Text)); err != nil {
			return "", err
		}
	}
	if x, err = x.placed(l, p.x.Staged); err != nil {
		return "", err
	}
	files := map[string]string{}
	if p.x.Staged != "" {
		if files, err = hashesIn(p.x.Staged, everyFile); err != nil {
			return "", err
		}
	}
	files[filepath.Base(x.Path())] = templates.TextHash(x.Source())
	return hashOfFiles(files), nil
}

func (d DependencyFacts) isTrustedWith(user DependencyFacts) bool {
	return user.Automation != nil && slices.ContainsFunc(user.Automation.Dependencies, func(row DependencyFacts) bool {
		return row.TrustedToo && row.Name == d.Name && row.Called == d.Called
	})
}

func (r *pageReviewed) shows(key string, approval trust.Approval, is DependencyFacts, turnsOn bool) {
	is.TrustedToo = true
	r.approvals[key], r.Things = approval.Normalized(), append(r.Things, is)
	if turnsOn {
		r.turnsOn = append(r.turnsOn, key)
	}
}

func (r *pageReviewed) stillUnmet() []problem.Problem {
	left := slices.Concat(r.lacks, problem.Without(statustree.AllRed(r.below...), statustree.Untrusted(r.below...)))
	for _, s := range statustree.Paused(slices.Concat(r.itself, r.below)...) {
		if slices.Contains(r.turnsOn, s.Of.Key()) {
			left = problem.Without(left, []problem.Problem{*s.Paused})
		} else {
			left = append(left, *s.Paused)
		}
	}
	return problem.EachOnce(left)
}

func (a *App) reviewKept(ctx context.Context, r *pageReviewed, k KeptInstalled) {
	kept, is := a.graph.thingAt(k.id).(needsTrust)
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
		p, pauses := o.(pausable)
		staysPaused := pauses && p.pausing().Load() != nil && o.installed().trusted.Load() != nil
		r.shows(o.Key(), rv.Approval, says, !staysPaused)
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
			if there, exists := a.graph.thingAt(l.To).(Dependency); exists && of == nil {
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
		r.shows(p.id(), approval, says, true)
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
	if _, err := optionalPage(id); err != nil {
		return PageChanged{}, err
	}
	itsTurnEnds, err := a.waitsItsTurn(ctx)
	if err != nil {
		return PageChanged{}, err
	}
	defer itsTurnEnds()
	defer func() { _ = os.RemoveAll(a.Layout.BuiltForReview(id)) }()
	r, err := a.reviewPage(ctx, id, log)
	defer r.ready.unstage()
	switch {
	case err != nil:
		return PageChanged{}, err
	case r.Shown != shown:
		return PageChanged{}, fmt.Errorf("nothing was installed: what %s comes with isn't what you were shown, so review it again", r.Title)
	}
	taken := &templatesTaken{Approvals: r.approvals, TurnOn: r.turnsOn}
	if !r.Installed {
		taken.Page = &fileWritten{write: a.listsPage(id, true), of: func(g *graph) hasAFile { return g.config() }}
	}
	note := r.note()
	if err = atomicfile.WriteJSON(a.Layout.comingTo(id), note); err == nil {
		err = a.takeIn(ctx, r.ready, taken)
	}
	if err == nil {
		err = a.finished(ctx, id, note)
	} else if !r.Installed {
		rest := context.WithoutCancel(ctx)
		err = errors.Join(err, a.graph.settle(rest), a.isntListed(rest, id))
	}
	if err != nil {
		return PageChanged{}, fmt.Errorf("%s isn't installed: %w", r.Title, err)
	}
	_ = a.graph.settle(ctx)
	done := PageChanged{ID: id, Added: r.Adds, Trusted: r.There, Paused: r.Paused, Kept: r.Kept}
	var unmet []problem.Problem
	for _, key := range slices.Sorted(maps.Keys(r.approvals)) {
		if n, is := a.graph.thingAt(key).(*automation); is {
			var not wontStart
			if n.looksFirst(ctx); errors.As(n.canStart(), &not) {
				unmet = append(unmet, not.because...)
			}
		}
	}
	done.Unmet = problem.Reasons(problem.EachOnce(unmet))
	return done, nil
}

type comingNote struct {
	Lists  bool
	Puts   map[string]string
	Staged []string
}

func (l Layout) comingTo(page string) string {
	return filepath.Join(l.BuiltForReview(page), "coming.json")
}

func (r *pageReviewed) note() comingNote {
	note := comingNote{Lists: !r.Installed, Puts: r.puts}
	for _, p := range r.ready {
		if p.x.Staged != "" {
			note.Staged = append(note.Staged, p.x.Staged)
		}
	}
	return note
}

func (a *App) finished(ctx context.Context, page string, note comingNote) error {
	err := os.Remove(a.Layout.comingTo(page))
	if err == nil {
		return nil
	}
	return errors.Join(err, a.undoes(context.WithoutCancel(ctx), page, note))
}

func (a *App) undoesHalfInstalledPages(ctx context.Context) error {
	for _, p := range product.Pages {
		raw, err := os.ReadFile(a.Layout.comingTo(p.ID))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		var note comingNote
		if err == nil {
			err = json.Unmarshal(raw, &note)
		}
		if err == nil {
			err = a.undoes(ctx, p.ID, note)
		}
		if err != nil {
			return err
		}
	}
	return os.RemoveAll(a.Layout.Reviewed())
}

func (a *App) undoes(ctx context.Context, page string, note comingNote) error {
	for _, staged := range note.Staged {
		if err := os.RemoveAll(staged); err != nil {
			return err
		}
	}
	var added []definedByFile
	for key, put := range note.Puts {
		if o, is := a.graph.thingAt(key).(needsTrust); is && hasFile(o) && a.stillAsPut(o, page, put) {
			added = append(added, o)
		}
	}
	if _, err := a.deletes(ctx, added, nil); err != nil || !note.Lists {
		return err
	}
	return a.isntListed(ctx, page)
}

func (a *App) stillAsPut(o needsTrust, page, put string) bool {
	if rec := o.installed().template.Load(); rec != nil && !rec.Matched && rec.Page != page {
		return false
	}
	path := o.fromFile().store.file(a.Layout, o.Name())
	if filepath.Ext(path) == prompts.Ext {
		hash, err := templates.FileHash(path)
		return err == nil && hashOfFiles(map[string]string{filepath.Base(path): hash}) == put
	}
	hash, err := hashOfFolder(filepath.Dir(path), everyFile)
	return err == nil && hash == put
}
