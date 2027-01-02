package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type appNode struct {
	tending
	looper.App
	boot      []part
	comesWith looper.NamedValue[comesWithTheApp]
	heardAll  looper.NamedValue[bool]
	today     *evaluating.Output[time.Time]
	followers looper.NamedValue[pointers[*follower]]
	topOfTheStatus
	listsOfTheApp
	notifications *evaluating.Output[*gathered]
	toSetUp       *evaluating.Output[*ToSetUp]
	appKeepers    *evaluating.Output[appKeepers]
	remotes       *evaluating.Output[*AsOf[[]runstatus.Remote]]
	providers     *evaluating.Output[*AsOf[[]Provider]]
	listable      *evaluating.Output[[]listable]
}

type keepsOpen interface {
	statustree.Node
	keepsOpen() evaluating.Input[bool]
}

type appKeeper struct {
	is   keepsOpen
	apps []string
}

type appKeepers []appKeeper

func (ks appKeepers) Same(as appKeepers) bool {
	return slices.EqualFunc(ks, as, func(a, b appKeeper) bool { return a.is == b.is && slices.Equal(a.apps, b.apps) })
}

type part struct {
	name string
	made func() thing
}

func partsOf(each ...func() thing) (parts []part) {
	for _, made := range each {
		parts = append(parts, part{made().Key(), made})
	}
	return parts
}

var (
	bootGraph   []part
	whatRefuses []part
)

func (g *graph) theApp() *appNode {
	n, _ := g.thingAt(theAppsKey).(*appNode)
	return n
}

func (*appNode) Name() string          { return "" }
func (*appNode) Key() string           { return theAppsKey }
func (*appNode) DecidesWhatOthersSay() {}

func (n *appNode) Implies() (says desired.Says) {
	for _, p := range n.boot {
		says.Implies = append(says.Implies, p.name)
	}
	return says
}

func setupProblem(what, fix said.Text, severity problem.Severity, step problem.Step) problem.Problem {
	return problem.Problem{What: what, Fix: fix, Step: step, Severity: severity, Setup: true, Opens: runstatus.Target{Action: "show-setup"}}
}

func blockingSetup(what, fix said.Text, step problem.Step) problem.Problem {
	p := setupProblem(what, fix, problem.Error, step)
	p.HidesBelow = true
	return p
}

type follower struct {
	of   []string
	next chan struct{}
}

func (g *graph) followedBy(of ...string) (next <-chan struct{}, noMore func()) {
	f := &follower{of, make(chan struct{}, 1)}
	is := func(now func(each []*follower) []*follower) {
		_ = g.apply(&changeOf[*appNode]{g.theApp(), func(w looper.Write, n *appNode) error {
			return n.followers.Holds(w, now(slices.Clone(n.followers.Load().each())))
		}})
	}
	is(func(each []*follower) []*follower { return append(each, f) })
	return f.next, func() {
		is(func(each []*follower) []*follower {
			return slices.DeleteFunc(each, func(o *follower) bool { return o == f })
		})
	}
}

func (g *graph) showsNext(what string) {
	for _, f := range g.theApp().followers.Load().each() {
		if !slices.Contains(f.of, what) {
			continue
		}
		select {
		case f.next <- struct{}{}:
		default:
		}
	}
}
