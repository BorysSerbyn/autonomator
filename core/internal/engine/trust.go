package engine

import (
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func (a *App) trustedRecord(name string) (trust.Record, bool, error) {
	records, err := a.trustRecords()
	rec, ok := records[name]
	return rec, ok, err
}

var forgetTrust = forgetter{left: "but not its trust", able: func(a *App) error {
	_, err := a.trustRecords()
	return err
}, forget: func(a *App, d deletion) error {
	defer a.Reread()
	return a.change(&forgotten{Name: d.name})
}}

func (a *App) Approval(x Installation) (trust.Approval, error) { return x.approval(a) }

func (a *App) Trust(x Installation) error {
	ap, err := x.approval(a)
	if err != nil {
		return err
	}
	return a.TrustWith(map[string]trust.Approval{x.Name(): ap})
}

func (a *App) TrustWith(approvals map[string]trust.Approval) error {
	if len(approvals) == 0 {
		return nil
	}
	defer a.Reread()
	return a.change(&trusted{Approvals: approvals, At: time.Now()})
}

type Review struct {
	Known, Trusted bool
	Changes        []string
	Approval       trust.Approval
	read           bool
}

func (a *App) Review(x Installation) (Review, error) {
	records, err := a.trustRecords()
	if err != nil {
		return Review{}, err
	}
	return a.reviewIn(records, x)
}

func (a *App) reviewIn(records map[string]trust.Record, x Installation) (Review, error) {
	rec, ok := records[x.Name()]
	r := Review{Known: ok, read: true}
	var err error
	r.Approval, err = x.approval(a)
	if err != nil || !ok {
		return r, err
	}
	r.Changes, r.Trusted = r.Approval.Changes(rec.Approval), r.Approval.Equal(rec.Approval)
	return r, nil
}

func (s *installationState) approve(a *App, x Installation) {
	ap, err := x.approval(a)
	s.approved.Store(&approved{ap: ap, err: err, fix: TrustCommand(x)})
}

func (s *installationState) review() (Review, error) {
	r := Review{read: true}
	ap := s.approved.Load()
	if ap == nil {
		return r, nil
	}
	r.Approval = ap.ap
	rec := s.trusted.Load()
	r.Known = rec != nil
	if ap.err != nil || rec == nil {
		return r, ap.err
	}
	c := s.compare(ap, rec)
	r.Changes, r.Trusted = c.changes, c.trusted
	return r, nil
}

func (s *installationState) compare(ap *approved, rec *trust.Record) *comparison {
	if c := s.compared.Load(); c != nil && c.ap == ap && c.rec == rec {
		return c
	}
	c := &comparison{ap: ap, rec: rec, changes: ap.ap.Changes(rec.Approval), trusted: ap.ap.Equal(rec.Approval)}
	s.compared.Store(c)
	return c
}

func (s *installationState) trustState() (why said.Text, p *problem.Problem) {
	ap := s.approved.Load()
	if ap == nil {
		return said.Text{}, nil
	}
	r, err := s.review()
	return r.state(ap.fix, err)
}

func (s *installationState) trustedItself() bool {
	why, p := s.trustState()
	return why.IsZero() && p == nil
}

func (r Review) why() said.Text {
	switch {
	case !r.Known:
		return said.T("not trusted yet")
	case !r.Trusted:
		return said.T("changed since you trusted it (" + strings.Join(r.Changes, "; ") + ")")
	}
	return said.Text{}
}

func (r Review) state(fix said.Text, err error) (why said.Text, p *problem.Problem) {
	switch why = r.why(); {
	case r.read && !r.Known:
	case err != nil:
		return said.Text{}, &problem.Problem{What: said.T("can't be checked: " + err.Error()), Severity: problem.Error}
	case why.IsZero():
		return said.Text{}, nil
	}
	return why, &problem.Problem{What: said.T("isn't trusted (", why, ")"), Fix: fix, Severity: problem.Error, Setup: true}
}

func (a *App) notTrusted(x Installation) (why said.Text, p *problem.Problem) {
	r, err := a.Review(x)
	return r.state(TrustCommand(x), err)
}

func (a *App) Untrusted(x Installation) (said.Text, error) {
	records, err := a.trustRecords()
	if err != nil {
		return said.Text{}, err
	}
	return a.untrustedWith(records, x)
}

func (a *App) untrustedWith(records map[string]trust.Record, x Installation) (said.Text, error) {
	r, err := a.reviewIn(records, x)
	switch why, p := r.state(TrustCommand(x), err); {
	case !why.IsZero():
		return said.T(why, ": review it with `", TrustCommand(x), "`"), nil
	case p != nil:
		return said.Text{}, &said.Error{Text: p.What}
	}
	return said.Text{}, nil
}

func TrustCommand(x Installation) said.Text {
	return said.T(said.Cmd(x.Store().Name(), "trust", x.Name()))
}

func LoadForEdit(path string, plugins []pluginapi.Plugin, secrets secrets.Store) (a *App, unlock func(), err error) {
	files := LayoutOf(path)
	if err := os.MkdirAll(files.Data(), 0o700); err != nil {
		return nil, nil, err
	}
	unlock, err = filelock.Lock(files.EditLock(), true)
	if err != nil {
		return nil, nil, err
	}
	if a, err = Load(path, plugins, secrets); err != nil {
		unlock()
		return nil, nil, err
	}
	return a, unlock, nil
}

type trusted struct {
	Approvals map[string]trust.Approval
	At        time.Time
}

func (c *trusted) Apply(g *graph) error {
	for name, ap := range c.Approvals {
		o, err := g.owner(name)
		if err != nil {
			return err
		}
		o.own().trusted.Store(&trust.Record{Approval: ap.Normalized(), TrustedAt: c.At})
	}
	return nil
}

type forgotten struct{ Name string }

func (c *forgotten) Apply(g *graph) error {
	g.forget(c.Name)
	return nil
}

func untrustedIn(ns []need) []problem.Problem {
	var out []problem.Problem
	for _, n := range ns {
		o, ok := n.to.(owner)
		if !ok || slices.ContainsFunc(out, func(p problem.Problem) bool { return p.On == n.Dependency() }) {
			continue
		}
		if why, _ := o.own().trustState(); why.IsZero() {
			continue
		}
		if p := blocking(n.to); p != nil {
			out = append(out, *p)
		}
	}
	return out
}
