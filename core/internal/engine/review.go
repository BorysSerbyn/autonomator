package engine

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type TrustReview struct {
	Trusted   bool
	Changes   []string
	Also      []string
	TurnOn    TurnOn
	Paused    []string
	Unmet     []runstatus.Reason
	Approval  trust.Approval
	Approvals map[string]trust.Approval

	PausedKeys     []string
	UnmetOnceAllOn []runstatus.Reason
}

type TurningOn int

const (
	OnlyTrust TurningOn = iota
	OnlyIt
	AllBelowToo
)

type (
	reviewAsked struct{ Store, Name string }
	reviewAct   struct{ Store, Name string }
)

func (c *Client) ReviewTrust(s Store, name string) (*TrustReview, error) {
	r, err := requested[TrustReview](context.Background(), c, &reviewAct{s.Name(), name}, io.Discard)
	return &r, err
}

func (x *reviewAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	g := d.live
	_ = g.settle(ctx)
	if p := g.config().problem(); p != nil {
		return nil, p.Err()
	}
	return g.review(storeNamed(x.Store), x.Name)
}

func (q *reviewAsked) answer(_ context.Context, g *graph) (any, error) {
	return g.review(storeNamed(q.Store), q.Name)
}

func (g *graph) review(s Store, name string) (any, error) {
	o, x, err := g.installationIn(s, name)
	if err != nil {
		return nil, err
	}
	if err := g.needsTakenIn(o); err != nil {
		return nil, err
	}
	t, err := x.turnOn(g.app)
	if err != nil {
		return nil, err
	}
	rv := reviewOf(o)
	if rv.Problem != nil && rv.Why.IsZero() {
		return nil, &said.Error{Text: rv.Problem.What}
	}
	r := TrustReview{Trusted: rv.Trusted, Changes: rv.Changes, TurnOn: t, Approval: rv.Approval, Approvals: map[string]trust.Approval{}}
	if !rv.Trusted {
		r.Approvals[o.Key()] = rv.Approval
	}
	below := statusesBelow(o)
	left := problem.Without(problem.EachOnce(append(t.Unfit, statustree.AllRed(below...)...)), statustree.Untrusted(below...))
	r.Unmet = problem.Reasons(left)
	for _, s := range statustree.Paused(below...) {
		r.Paused, r.PausedKeys = append(r.Paused, s.Of.Name()), append(r.PausedKeys, s.Of.Key())
		left = problem.Without(left, []problem.Problem{*s.Paused})
	}
	r.UnmetOnceAllOn = problem.Reasons(left)
	for _, y := range trustedWith(needsBelow(o)) {
		if rv := reviewOf(y); !rv.Why.IsZero() {
			r.Approvals[y.Key()], r.Also = rv.Approval, append(r.Also, calledByKey(y.Key()))
		}
	}
	r.Trusted = r.Trusted && len(r.Also) == 0
	return r, nil
}

func (c *Client) ReviewView(name string, r *TrustReview) (HookFacts, error) {
	v, err := c.HookView(name)
	v.Changes = r.Changes
	return v, err
}

func beginsOnceTrusted(approved map[string]trust.Approval) (apps []statustree.Node, begins bool) {
	for key := range approved {
		if name, is := strings.CutPrefix(key, appKey); is {
			apps = append(apps, newExternalApp(name))
		}
		begins = begins || strings.HasPrefix(key, datasetKey)
	}
	return apps, begins || len(apps) > 0
}

func (c *Client) ApplyTrust(s Store, name string, r *TrustReview, on TurningOn) (said.Text, error) {
	if err := c.asks(&trusted{Approvals: r.Approvals, At: time.Now()}); err != nil {
		return said.Text{}, err
	}
	if apps, begins := beginsOnceTrusted(r.Approvals); begins {
		c.asksToCheck(apps...)
	}
	var done []said.Text
	if _, self := r.Approvals[s.key(name)]; self {
		done = append(done, said.T("Trusted "+name))
	}
	for _, also := range r.Also {
		done = append(done, said.T("Trusted its "+also))
	}
	if on != OnlyTrust {
		turning := &turnedOn{Store: s.Name(), Name: name, On: true}
		if on == AllBelowToo {
			turning.WithIt = r.PausedKeys
		}
		if err := c.asks(turning); err != nil {
			return said.Text{}, err
		}
	}
	if on != OnlyTrust && r.TurnOn.Resumes {
		done = append(done, r.TurnOn.Resumed)
	}
	if on == AllBelowToo && len(r.Paused) > 0 {
		done = append(done, said.T("Turned on "+strings.Join(r.Paused, ", ")+" too"))
	}
	after, err := answered[TrustReview](c, &reviewAsked{s.Name(), name})
	if err != nil {
		return said.Text{}, err
	}
	for _, unmet := range after.Unmet {
		before := "Before it runs, " + unmet.Text
		if unmet.Fix != "" {
			before += " (fix: " + unmet.Fix + ")"
		}
		done = append(done, said.T(before))
	}
	return said.T(said.Join(". ", done...), "."), nil
}
