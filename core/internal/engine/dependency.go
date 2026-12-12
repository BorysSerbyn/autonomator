package engine

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/former"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

type Dependency interface {
	Name() string
	Unmet(a *App, off bool) *problem.Problem
}

type Resolvable interface {
	Dependency
	Resolve(ctx context.Context, a *App, off bool, c claim) (release func(), keep *os.File, err error)
}

type Dependent interface {
	Name() string
	Dependencies(a *App) Dependencies
}

type Dependencies []struct {
	Dependency
	Off bool
}

func (ds *Dependencies) Add(d Dependency, off bool) {
	*ds = append(*ds, struct {
		Dependency
		Off bool
	}{d, off})
}

type nested interface {
	Dependency
	Dependent
	view() DependentView
}

type DependentView struct {
	Kind string `json:"kind" jsonschema:"enum=plugin,enum=program,enum=hook,enum=stream"`
	Name string `json:"name"`
}

func (v *DependentView) UnmarshalJSON(b []byte) error {
	type plain DependentView
	return former.Unmarshal(b, (*plain)(v))
}

func cantBeOff(what string) *problem.Problem {
	return &problem.Problem{Text: "needs " + what + " turned off, which isn't supported"}
}

type node struct {
	Dependency
	Off     bool
	by      []DependentView
	problem *problem.Problem
}

func identity(d Dependency) string { return fmt.Sprintf("%T %s", d, d.Name()) }

func (ds Dependencies) walk(a *App, checked bool) []node {
	var out []node
	at := map[string]int{}
	var visit func(ds Dependencies, by DependentView)
	visit = func(ds Dependencies, by DependentView) {
		for _, d := range ds {
			n, isNested := d.Dependency.(nested)
			who := by
			if isNested {
				who = n.view()
			}
			key := fmt.Sprint(identity(d.Dependency), d.Off)
			i, seen := at[key]
			if !seen {
				i, at[key] = len(out), len(out)
				out = append(out, node{Dependency: d.Dependency, Off: d.Off})
				if checked {
					out[i].problem = d.Unmet(a, d.Off)
				}
			}
			if !slices.Contains(out[i].by, who) {
				out[i].by = append(out[i].by, who)
			}
			if isNested && !seen && out[i].problem == nil {
				visit(n.Dependencies(a), who)
			}
		}
	}
	visit(ds, DependentView{})
	return out
}

func (ds Dependencies) Unmet(a *App) []problem.Problem {
	var out []problem.Problem
	for _, r := range ds.walk(a, true) {
		if r.problem != nil {
			out = append(out, r.spoken(*r.problem))
		}
	}
	return out
}

func (r node) spoken(p problem.Problem) problem.Problem {
	p.Text = spokenBy(r.by, p.Text)
	if len(r.by) == 1 && r.by[0].Kind == programs.KindStream {
		p.Stream = r.by[0].Name
	}
	return p
}

func spokenBy(by []DependentView, predicate string) string {
	if slices.Contains(by, DependentView{}) {
		return "it " + predicate
	}
	who := make([]string, len(by))
	for i, v := range by {
		who[i] = "its " + v.Kind + " " + v.Name
	}
	if len(by) > 1 {
		predicate = strings.Replace(predicate, "needs ", "need ", 1)
	}
	return strings.Join(who, " and ") + " " + predicate
}

func (ds Dependencies) conflict(a *App) *problem.Problem {
	off := map[string]bool{}
	for _, r := range ds.walk(a, false) {
		if was, ok := off[identity(r.Dependency)]; ok && was != r.Off {
			return &problem.Problem{Text: "it both needs and holds " + r.Name() + ": an app it holds closed can't be running for it"}
		}
		off[identity(r.Dependency)] = r.Off
	}
	return nil
}

func blocks(ps []problem.Problem) bool {
	return slices.ContainsFunc(ps, func(p problem.Problem) bool { return p.Outcome == "" })
}

type unmetError struct{ problem.Problem }

func (e unmetError) Error() string { return e.Err().Error() }

type claim struct {
	by    string
	holds bool
}

var turnPoll = 500 * time.Millisecond

type turnStep func() (release func(), inherit *os.File, err error)

type waitError struct{ reason string }

func (e waitError) Error() string { return e.reason }

func (ds Dependencies) meet(ctx context.Context, a *App, c claim) ([]turnStep, error) {
	if p := ds.conflict(a); p != nil {
		return nil, p.Err()
	}
	leaves := ds.walk(a, false)
	slices.SortStableFunc(leaves, func(x, y node) int { return strings.Compare(x.Name(), y.Name()) })
	steps := make([]turnStep, len(leaves))
	for i, r := range leaves {
		steps[i] = func() (func(), *os.File, error) {
			if p := r.Unmet(a, r.Off); p != nil {
				return nil, nil, unmetError{r.spoken(*p)}
			}
			if res, ok := r.Dependency.(Resolvable); ok {
				return res.Resolve(ctx, a, r.Off, c)
			}
			return func() {}, nil, nil
		}
	}
	return steps, nil
}
