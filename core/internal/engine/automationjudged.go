package engine

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const (
	startGrace = 2 * time.Minute
)

func (g *graph) judgesAutomation(n *automation) {
	set := g.evaluator(n, HowItsSet, evaluating.Of5(&n.definition, &n.unloaded, &n.unwritten, &n.trusted, &n.paused, n.howItsSet))
	n.runsGo = g.evaluator(n, HowItsRunsGo, evaluating.Of4(set, n.runsRead(), n.toDoRead(), g.theTime(), n.howItsRunsGo))
	facts := g.evaluator(n, WhatElseItKnows, evaluating.Of5(set, &n.folderIs, &n.ping, &n.waiting.held, &n.circles, n.whatElseItKnows))
	g.judges(n, evaluating.Of5(set, n.runsGo, facts, &n.taken, g.hooksGoing(n), n.judged))
	n.row = g.evaluator(n, ItsRow, evaluating.Of4(n.status, &n.unloaded, needsOfIts(n), g.theApp().grey(), n.asRow))
	n.description = g.evaluator(n, WhatItSays, evaluating.Of2(n.status, n.row, n.describedAbove))
}

type automationSet struct {
	def          *automationDefinition
	gone         bool
	installed    bool
	enabled      bool
	neverTrusted bool
	pastRate     *said.Text
	wrong        *problem.Problem
	untrusted    *problem.Problem
	outdated     map[string]string
}

func (is automationSet) runnable() *automationDefinition {
	if is.gone || !is.def.runs() {
		return nil
	}
	return is.def
}

func (n *automation) howItsSet(def *automationDefinition, why *unloaded, unwritten *pointers[*unwrittenRun], rec *trust.Record, paused *pause) automationSet {
	going := goingAmong(unwritten.each())
	there := def != nil || why != nil
	is := automationSet{gone: !there && len(going) > 0, installed: there, enabled: there && paused == nil, neverTrusted: rec == nil, outdated: map[string]string{}}
	is.def = shownOf(def, is.gone, going)
	for id, with := range going {
		switch {
		case is.gone:
			is.outdated[id] = "though its file is deleted"
		case !evaluating.Same(with, def):
			is.outdated[id] = "on the version before your edit"
		}
	}
	if paused != nil {
		is.pastRate = paused.PastRate
	}
	if is.gone {
		return is
	}
	if is.wrong = n.wrongAs(def, why, there); is.wrong == nil {
		if p := reviewWith(def, rec).Problem; p != nil {
			p.What, p.Setup, p.Opens = said.T(n.name+" ", p.What), true, runstatus.Target{Hook: n.name, Section: def.Section()}.Aimed("")
			is.untrusted = p
		}
	}
	return is
}

type toDoRead struct {
	open       []runstatus.Gap
	catchingUp *runstatus.CatchingUp
	place      *occurrence.Place
}

type aToDoList interface {
	statustree.Node
	toDoRead() evaluating.Input[toDoRead]
	openGaps(now time.Time) []runstatus.Gap
	catchesUp() bool
}

func (n *automation) toDoRead() evaluating.Input[toDoRead] {
	return evaluating.Of1(alongLines(&n.lines, aToDoList.toDoRead), func(each []toDoRead) (is toDoRead) {
		for _, r := range each {
			is = r
		}
		return is
	})
}

type runsGo struct {
	ran      runstatus.Ran
	running  bool
	busy     bool
	gaps     string
	problems []problem.Problem
	next     *time.Time
	soon     string
	opens    runstatus.Target
	unwell   *noSupply
}

func (n *automation) howItsRunsGo(is automationSet, runs runsRead, kept toDoRead, now time.Time) runsGo {
	def := is.runnable()
	out := runsGo{ran: runstatus.Ran{CatchingUp: kept.catchingUp}, running: runningNow(runs.last, now)}
	out.busy = out.running || runs.last != nil && runs.last.Outcome == runstatus.OutcomeQueued
	if def != nil && def.Config.StandsAlone {
		if open := todo.GapsSince(kept.open, now.Add(-def.Config.CatchUpWindow)); len(open) > 0 {
			out.ran.Gaps, out.ran.OldestGap = len(open), &open[0]
			out.gaps = gapsText(len(open), open[0].At)
		}
	}
	if last := copied(runs.last); last != nil {
		if why := is.outdated[last.ID]; why != "" && last.Outcome == runstatus.OutcomeRunning {
			last.Reason = why
		}
		last.Health, out.ran.LastRun = last.Outcome.Health(), last
	}
	trouble, run := runTrouble(n.name, runs.last, now)
	switch oldest := out.ran.OldestGap; {
	case run != "":
		out.opens.Run = run
	case oldest != nil:
		out.opens.Run, out.opens.Gaps = oldest.Run, true
	}
	if !is.enabled {
		return out
	}
	if def != nil {
		if out.next = def.Config.Next(n.name, now); out.next != nil {
			out.soon = words.Soon(*out.next, now)
		}
		if at, late := cmp.Or(kept.place, &occurrence.Place{}).Overdue(n.name, def.Config.Schedule, now, startGrace); late && !busy(out.ran) {
			out.problems = append(out.problems, problem.Problem{What: said.F("%s didn't start at %s: the daemon may be stuck", n.name, at.Local().Format("15:04")), Severity: problem.Error})
		}
	}
	if !trouble.IsZero() {
		p := problem.Problem{What: trouble, Severity: problem.Error, StoppedBy: runs.last.StoppedBy}
		if run != "" {
			p.Fix = said.T(said.Cmd("runs", "show", run))
		}
		out.problems = append(out.problems, p)
	} else if was := runs.settled; was != nil && was.Outcome.Health() == runstatus.HealthError {
		out.unwell = &noSupply{n.name, outcomeText(was.Outcome) + ", and hasn't succeeded since", said.T(said.Cmd("runs", "show", was.ID)), true}
	}
	if out.ran.Gaps > 0 {
		out.problems = append(out.problems, problem.Problem{What: said.T(n.name + ": " + out.gaps), Severity: problem.Attention,
			Fix: said.T(said.Cmd(Hooks.Name(), "catch-up", n.name))})
	}
	if runs.priced.Unpriced != "" {
		out.problems = append(out.problems, problem.Problem{What: said.T(n.name + "'s runs aren't counted toward the LLM budget: no price is known for " + runs.priced.Unpriced), Severity: problem.Attention,
			Fix: said.T("run it on a model with a known price, or update "+product.Name+": `", said.Cmd("update"), "`")})
	}
	return out
}

type automationFacts struct {
	inItsFile []problem.Problem
	circle    *problem.Problem
	others    []problem.Problem
	unread    bool
}

func (n *automation) whatElseItKnows(is automationSet, folder *folderRead, ping *pingKept, waits *[]string, circles *[][]string) automationFacts {
	var out automationFacts
	if !is.gone && is.wrong == nil {
		out.unread = folder.unchecked(is.def) || ping.awaited(is.def)
		out.inItsFile = n.fileProblems(is.def, folder)
		if circles != nil {
			out.circle = inACircle(n.name, *circles)
		}
		if ping != nil && ping.unkept != nil && onPings(is.def.On) {
			out.inItsFile = append(out.inItsFile, *ping.unkept)
		}
	}
	if why := is.pastRate; why != nil {
		out.others = append(out.others, problem.Problem{What: said.T(n.name+" was paused: ", *why), Fix: said.T(said.Cmd(Hooks.Name(), "resume", n.name)), Severity: problem.Error})
	}
	waiting := 0
	if waits != nil {
		waiting = len(*waits)
	}
	if err := notifications.Full(n.name, waiting); err != nil && is.enabled {
		out.others = append(out.others, problem.Problem{What: said.TextOf(err), Fix: said.T(said.Cmd("notifications", "list", "--waiting")), Severity: problem.Error})
	}
	out.others = append(out.others, waitingProblems(n.name, waiting)...)
	return out
}

func waitingProblems(name string, waiting int) []problem.Problem {
	if waiting == 0 {
		return nil
	}
	what := name + ": 1 notification waits for me to acknowledge it"
	if waiting > 1 {
		what = name + ": " + strconv.Itoa(waiting) + " notifications wait for me to acknowledge them"
	}
	return []problem.Problem{{What: said.T(what), Fix: said.T(said.Cmd("notifications", "list", "--waiting")),
		Severity: problem.Attention, PassesPause: true, Opens: runstatus.Target{Action: "show-notifications"}}}
}

func (n *automation) judged(is automationSet, runs runsGo, facts automationFacts, taken *fileTaken, hooks hooksGo) statustree.Verdict {
	v := statustree.Verdict{NotTakenIn: taken == nil, DueACheck: facts.unread, Target: runs.opens, Runs: &statustree.Activity{Off: !is.enabled && !is.gone, Busy: runs.busy}}
	v.Target.Hook, v.Target.Section = n.name, n.sectionOf(is.def)
	v.Target = v.Target.Aimed("")
	v.Untrusted = is.untrusted != nil
	if is.installed && !is.enabled && is.pastRate == nil {
		v.Offers = &statustree.Offer{Of: noSupply{n.name, "is paused", said.T(said.Cmd(Hooks.Name(), "resume", n.name)), false}}
	} else if runs.unwell != nil {
		v.Offers = &statustree.Offer{Of: *runs.unwell}
	}
	shown := automationShown{name: n.name, section: v.Target.Section, set: is, runs: runs, own: facts.inItsFile, circle: facts.circle}
	for _, p := range []*problem.Problem{facts.circle, is.untrusted, is.wrong} {
		if p != nil {
			shown.own = slices.Insert(slices.Clone(shown.own), 0, *p)
		}
	}
	shown.facts = slices.Concat(facts.others, hooks.problems)
	if taken != nil {
		v.Problems = slices.Concat(shown.own, runs.problems, facts.others)
	}
	for i, p := range v.Problems {
		v.Problems[i].PassesPause = p.PassesPause || !is.enabled && (!is.installed || is.pastRate != nil || p.Setup && is.neverTrusted)
	}
	v.Combines = automationAndItsNeeds{n.name, is.runnable()}
	v.Shows = shown
	return hooks.shownIn(v)
}

type automationAndItsNeeds struct {
	name string
	def  *automationDefinition
}

func (a automationAndItsNeeds) Combined(offered []any) []problem.Problem {
	if a.def == nil {
		return nil
	}
	return append(a.unfit(offered), reliesOnNoSupply(a.name, offered)...)
}

func (a automationAndItsNeeds) unfit(offered []any) []problem.Problem {
	_, notAllowed := allowed(a.name, a.def.Prompt, offeredIn(offered))
	return slices.Concat(cantRunOn(a.def.Definition, a.def.Config, offered), triggerProblems(a.def.Definition, offered), notAllowed)
}

type automationShown struct {
	name, section string
	set           automationSet
	runs          runsGo
	own, facts    []problem.Problem
	circle        *problem.Problem
}

var errBelowNotRead = errors.New("something it needs isn't read yet")

func (a automationShown) readiness(is *statustree.Status) readiness {
	rd := readiness{def: a.set.def, enabled: a.set.enabled, wrong: a.set.wrong, is: is, shown: a}
	if rd.def != nil {
		rd.Config = rd.def.Config
	}
	if !statustree.TakenIn(is.Below...) {
		rd.lacks = errBelowNotRead
	}
	own := slices.Concat(is.ItsOwn(a.own), is.Combined)
	rd.found = append(slices.Clone(own), statustree.Reaching(is.Below...)...)
	for _, p := range problem.Errors(own) {
		if p.Setup {
			rd.untrusted = append(rd.untrusted, p)
		} else {
			rd.blocked = append(rd.blocked, p)
		}
	}
	rd.untrusted = append(rd.untrusted, statustree.Untrusted(is.Below...)...)
	for _, s := range statustree.Unmet(is.Below...) {
		named := func(p problem.Problem) bool { return p.On == problem.Thing(s.Of) }
		if s.Outcome == "" && !slices.ContainsFunc(rd.untrusted, named) && !slices.ContainsFunc(rd.blocked, named) {
			rd.blocked = append(rd.blocked, *s.Blocking())
		}
	}
	if a.circle != nil {
		rd.heldBack = append(rd.heldBack, *a.circle)
	}
	rd.heldBack = append(rd.heldBack, whatHoldsBack(is.Below)...)
	rd.blocked = append(rd.blocked, rd.heldBack...)
	return rd
}

func (rd readiness) unfitOnceTrusted() []problem.Problem {
	unfit := automationAndItsNeeds{rd.shown.name, rd.def}.unfit(statustree.Offered(rd.is.Below))
	return slices.DeleteFunc(problem.Errors(rd.is.ItsOwn(append(slices.Clone(rd.shown.own), unfit...))), func(p problem.Problem) bool { return p.Setup })
}

func (rd readiness) entry() runstatus.Entry {
	a := rd.shown
	e := runstatus.Entry{Name: a.name, Shown: runstatus.Shown{Section: a.section}, Enabled: rd.enabled, Ran: a.runs.ran, GapsText: a.runs.gaps, Running: a.runs.running}
	e.Problems = reasonsWithUntrusted(append(slices.Clone(rd.found), rd.is.ItsOwn(a.facts)...), rd.untrusted)
	if d := rd.def; d != nil && d.On != nil {
		e.Stream = d.On.Stream
	}
	if rd.enabled && !rd.broken() && rd.standing() != occurrence.Held {
		e.NextRunAt = a.runs.next
	}
	e.Target, e.Health = runstatus.Target{Hook: e.Name, Section: e.Section}.Aimed(""), rd.is.Is().Health
	return e
}

func (a automationShown) Shown(is *statustree.Status) (*runstatus.Entry, said.Text) {
	e := a.readiness(is).entry()
	switch {
	case a.set.enabled || a.set.gone:
		return &e, calm(e, a.runs.soon)
	case !a.set.installed:
		return nil, said.Text{}
	}
	return &e, said.Text{}
}
