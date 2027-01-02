package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type appNode struct {
	tending
	boot        []part
	desired     desiredGraph
	exists      *existing.List[statustree.Node]
	comesWith   state.NamedValue[comesWithTheApp]
	decider     *Controller
	maker       *Controller
	keeper      *Controller
	looks       state.NamedValue[bool]
	running     hasBegun
	started     hasStarted
	runner      runsTheStreams
	heardAll    state.NamedValue[bool]
	today       *evaluating.Output[time.Time]
	lastChanges lastChanges
	rememberer  *Controller
	followers   state.NamedValue[pointers[*follower]]
	topOfTheStatus
	listsOfTheApp
	notifications *evaluating.Output[*gathered]
	toSetUp       *evaluating.Output[*ToSetUp]
	appKeepers    *evaluating.Output[appKeepers]
	remotes       *evaluating.Output[*AsOf[[]runstatus.Remote]]
	providers     *evaluating.Output[*AsOf[[]Provider]]
	listable      *evaluating.Output[[]listable]
}

const thatItBegan = "that it began"

type hasBegun struct{ state.NamedValue[bool] }

func (*hasBegun) Called() string { return thatItBegan }

func (n *appNode) begun() bool { return n.running.Load() != nil }

const thatItStarted = "that it started"

type hasStarted struct{ state.NamedValue[bool] }

func (*hasStarted) Called() string { return thatItStarted }

func (n *appNode) isShown() bool { return n.started.Load() != nil }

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

type streamsRunner struct{ *outside.Runner }

func (r streamsRunner) Same(as streamsRunner) bool { return r.Runner == as.Runner }

const whatRunsTheStreams = "what runs the streams"

type runsTheStreams struct {
	state.NamedValue[streamsRunner]
}

func (*runsTheStreams) Called() string { return whatRunsTheStreams }

const theLastChanges = "the last changes"

type lastChanges struct {
	state.NamedValue[passing.Kept]
}

func (*lastChanges) Called() string { return theLastChanges }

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
	n, _ := g.exists.At(theAppsKey).(*appNode)
	return n
}

func (*appNode) Name() string          { return "" }
func (*appNode) Key() string           { return theAppsKey }
func (*appNode) decidesWhatOthersSay() {}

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
		_ = g.writer.apply(&changeOf[*appNode]{g.theApp(), func(w state.Write, n *appNode) error {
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
