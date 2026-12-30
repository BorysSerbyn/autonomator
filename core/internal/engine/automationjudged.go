package engine

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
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
	facts := g.evaluator(n, WhatElseItKnows, evaluating.Of6(set, &n.folderIs, &n.ping, &n.waiting.held, &n.stuck, &n.lines, n.whatElseItKnows))
	g.judges(n, evaluating.Of6(set, n.runsGo, facts, &n.circles, &n.taken, g.hooksGoing(n), n.judged))
	n.row = g.evaluator(n, ItsRow, evaluating.Of5(n.status, &n.unloaded, needsOfIts(n), g.theApp().listable, g.theApp().grey(), n.asRow))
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

func (is automationSet) paused(name string) *problem.Problem {
	what := said.T(name + " is paused")
	if is.pastRate != nil {
		what = said.T(name+" was paused: ", *is.pastRate)
	}
	return &problem.Problem{What: what, Fix: said.T(said.Cmd(Hooks.Name(), "resume", name)), Severity: problem.Error}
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
	unwell   *problem.Problem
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
	trouble, failed := runTrouble(n.name, runs, now)
	switch oldest := out.ran.OldestGap; {
	case failed != nil:
		out.opens.Run = failed.ID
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
		p := problem.Problem{What: trouble, Severity: problem.Error}
		if failed != nil {
			p.Fix, p.StoppedBy, p.Failed = said.T(said.Cmd("runs", "show", failed.ID)), failed.StoppedBy, failed
		}
		out.problems = append(out.problems, p)
	} else if was := runs.settled; was != nil && was.Outcome.Health() == runstatus.HealthError {
		out.unwell = &problem.Problem{What: said.T(n.name + " " + outcomeText(was.Outcome) + ", and hasn't succeeded since"), Fix: said.T(said.Cmd("runs", "show", was.ID)), Severity: problem.Error, Quiet: true, Opens: runstatus.Target{Hook: n.name, Run: was.ID}.Aimed("")}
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
	lacksItself []problem.Problem
	inItsFile   []problem.Problem
	others      []problem.Problem
	unread      []problem.Problem
	dueACheck   bool
	on          itsProvider
}

func (n *automation) whatElseItKnows(is automationSet, folder *folderRead, ping *pingKept, waits, stuck *[]string, lines *pointers[line]) (out automationFacts) {
	switch {
	case is.gone:
	case is.wrong != nil:
		out.lacksItself = []problem.Problem{*is.wrong}
	default:
		out.dueACheck = folder.unchecked(is.def) || ping.awaited(is.def)
		hangs := isAmong(n.checker.Name(), stuck)
		if folder.unchecked(is.def) && !hangs {
			out.unread = []problem.Problem{notReadYet("its folder " + is.def.folder() + " hasn't answered yet")}
		}
		out.lacksItself, out.inItsFile = n.howItsFolderIs(is.def, folder, hangs), n.fileProblems(is.def)
		if is.def.Prompt != nil {
			if out.on = itsProviderAmong(lines); out.on.provider == "" {
				out.on.none = withoutAProvider(is.def)
				none := *out.on.none
				none.What = said.T(n.name+": ", none.What)
				out.lacksItself = append(out.lacksItself, none)
			}
		}
		if ping != nil && ping.unkept != nil && onPings(is.def.On) {
			out.inItsFile = append(out.inItsFile, *ping.unkept)
		}
	}
	if is.pastRate != nil {
		out.others = append(out.others, *is.paused(n.name))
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

func (n *automation) judged(is automationSet, runs runsGo, facts automationFacts, circles *[][]string, taken *fileTaken, hooks hooksGo) statustree.Verdict {
	v := statustree.Verdict{NotTakenIn: taken == nil, DueACheck: facts.dueACheck, Target: runs.opens, Runs: &statustree.Activity{Off: !is.enabled && !is.gone, Busy: runs.busy}}
	v.Target.Hook, v.Target.Section = n.name, n.sectionOf(is.def)
	v.Target = v.Target.Aimed("")
	v.Untrusted, v.Offers = is.untrusted != nil, &statustree.Offer{Of: notReady{runs.unwell}}
	if is.installed && !is.enabled {
		v.Paused = is.paused(n.name)
		if v.Paused.Opens = v.Target; is.pastRate == nil {
			v.Offers.Of = notReady{v.Paused}
		}
	}
	shown := automationShown{name: n.name, section: v.Target.Section, set: is, runs: runs, on: facts.on, lacksItself: facts.lacksItself, unread: facts.unread}
	if def := is.runnable(); def != nil {
		shown.runNeeds = append(actionNeeds(def, facts.on.provider), whatItReliesOn(def.Definition)...)
	}
	if circles != nil {
		shown.runNeeds = slices.DeleteFunc(shown.runNeeds, func(l desired.Line) bool { return desired.IsInACircle(l, *circles) })
	}
	if is.untrusted != nil {
		shown.own = []problem.Problem{*is.untrusted}
	}
	shown.own = slices.Concat(shown.own, shown.lacksItself, facts.inItsFile)
	shown.facts = slices.Concat(facts.others, hooks.problems)
	if taken != nil {
		v.Problems = slices.Concat(shown.own, runs.problems, facts.others)
	}
	for i, p := range v.Problems {
		v.Problems[i].PassesPause = p.PassesPause || !is.enabled && (!is.installed || is.pastRate != nil || p.Setup && is.neverTrusted)
	}
	v.Combines = automationAndItsNeeds{n.name, is.runnable(), inACircle(n.name, circles)}
	v.Shows = shown
	return hooks.shownIn(v)
}

type automationAndItsNeeds struct {
	name   string
	def    *automationDefinition
	circle *problem.Problem
}

func (a automationAndItsNeeds) Combined(offered []any) []problem.Problem {
	if a.def == nil {
		return nil
	}
	out := whatIsntReady(offered)
	if a.circle != nil {
		out = append(out, *a.circle)
	}
	_, notAllowed := allowed(a.name, a.def.Prompt, offeredIn(offered))
	return slices.Concat(out, cantRunOn(a.def.Definition, a.def.Config, offered), notAllowed, triggerProblems(a.def.Definition, offered))
}

type automationShown struct {
	name, section string
	set           automationSet
	runs          runsGo
	on            itsProvider
	own, facts    []problem.Problem
	lacksItself   []problem.Problem
	unread        []problem.Problem
	runNeeds      Dependencies
}

var errBelowNotRead = errors.New("something it needs isn't read yet")

func (a automationShown) notRead(is *statustree.Status) []problem.Problem {
	unread := slices.Clone(a.unread)
	var needed []*statustree.Status
	for _, l := range a.runNeeds {
		if i := slices.IndexFunc(is.Below, func(b *statustree.Status) bool { return b.Of.Key() == l.To }); i >= 0 {
			needed = append(needed, is.Below[i])
		} else {
			unread = append(unread, notReadYet("the "+calledByKey(l.To)+" isn't read yet"))
		}
	}
	for _, s := range statustree.Unread(needed...) {
		unread = append(unread, notReadYet("the "+calledByKey(s.Of.Key())+" isn't read yet"))
	}
	return is.ItsOwn(unread)
}

func notReadYet(what string) problem.Problem {
	return problem.Problem{What: said.T(what), Severity: problem.Error, Quiet: true}
}

func (a automationShown) readiness(is *statustree.Status) readiness {
	rd := readiness{def: a.set.def, enabled: a.set.enabled, wrong: a.set.wrong, is: is, shown: a}
	if rd.def != nil {
		rd.Config = rd.def.Config
	}
	if !statustree.TakenIn(is.Below...) {
		rd.notTakenIn = errBelowNotRead
	}
	own := slices.Concat(is.ItsOwn(a.own), is.Combined)
	rd.found = append(slices.Clone(own), statustree.Reaching(is.Below...)...)
	for _, p := range problem.Errors(own) {
		if p.Setup {
			rd.untrusted = append(rd.untrusted, p)
		}
	}
	rd.untrusted = append(rd.untrusted, statustree.Untrusted(is.Below...)...)
	return rd
}

func (rd readiness) entry() runstatus.Entry {
	a := rd.shown
	e := runstatus.Entry{Name: a.name, Shown: runstatus.Shown{Section: a.section}, Enabled: rd.enabled, Ran: a.runs.ran, GapsText: a.runs.gaps, Running: a.runs.running}
	e.Problems = reasonsWithUntrusted(append(slices.Clone(rd.found), rd.is.ItsOwn(a.facts)...), rd.untrusted)
	if d := rd.def; d != nil && d.On != nil {
		e.Stream = d.On.Stream
	}
	if rd.isOn() && len(rd.keepsItFromRunning()) == 0 {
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
