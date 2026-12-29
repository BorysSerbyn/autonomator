package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/waits"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type readiness struct {
	Config RunConfig
	Tools  []mcp.Tool

	node      *automation
	def       *automationDefinition
	enabled   bool
	wrong     *problem.Problem
	is        *statustree.Status
	shown     automationShown
	found     []problem.Problem
	untrusted []problem.Problem
	blocked   []problem.Problem
	lacks     error
}

func (rd readiness) Problems() []problem.Problem { return problem.Errors(rd.found) }

func (rd readiness) Err() error {
	if ps := rd.Problems(); len(ps) > 0 {
		return ps[0].Err()
	}
	return nil
}

func (rd readiness) broken() bool { return rd.wrong != nil }

func (rd readiness) runs() bool {
	return len(rd.untrusted) == 0 && len(rd.blocked) == 0 && rd.lacks == nil
}

func (rd readiness) standing() occurrence.Standing {
	switch {
	case !rd.enabled || rd.broken():
		return occurrence.Off
	case rd.runs():
		return occurrence.Ready
	case rd.Config.Schedule != "" && (len(rd.blocked) > 0 || rd.lacks != nil):
		return occurrence.Held
	}
	return occurrence.Off
}

func (rd readiness) off() (why string) {
	n := rd.node
	switch {
	case !hasFile(n):
		return "it was deleted"
	case rd.broken():
		return "its file stopped loading"
	case !n.enabled():
		return "it was paused"
	case n.streamPaused():
		return "its stream was paused"
	case len(rd.untrusted) > 0:
		return "it, or something it needs, lost its trust"
	}
	return ""
}

func (n *automation) itsHooks() []Hook { return append([]Hook{n.automator}, n.tending.itsHooks()...) }

func (n *automation) standing() occurrence.Standing {
	if !n.enabled() || n.streamPaused() {
		return occurrence.Off
	}
	return n.assess().standing()
}

func (g *graph) assess(name string) (readiness, error) {
	n, err := g.automationNamed(name)
	if err != nil {
		return readiness{}, err
	}
	return n.assess(), nil
}

func (n *automation) assess() readiness {
	is := statusNow(n)
	rd := is.Shows.(automationShown).readiness(is)
	rd.node, rd.lacks = n, n.g.needsTakenIn(n)
	return rd
}

func (n *automation) present() bool { return hasFile(n) || n.gone() }

func (n *automation) belowTheApp() placeBelowTheApp { return amongMyAutomations.onlyIf(n.present()) }

func (n *automation) gone() bool { return !hasFile(n) && len(n.going()) > 0 }

type inFlight = map[string]*automationDefinition

func (n *automation) going() inFlight {
	if m := n.inFlight.Load(); m != nil {
		return *m
	}
	return nil
}

func (n *automation) started(id string, with *automationDefinition) {
	now := map[string]*automationDefinition{id: with}
	maps.Copy(now, n.going())
	n.inFlight.Store(&now)
}

func (n *automation) finished(id string) {
	now := maps.Clone(n.going())
	delete(now, id)
	n.inFlight.Store(&now)
}

func (n *automation) shown() *automationDefinition {
	return shownOf(n.definition.Load(), n.gone(), n.going())
}

func shownOf(def *automationDefinition, gone bool, going inFlight) *automationDefinition {
	if !gone {
		return def
	}
	return going[slices.Max(slices.Collect(maps.Keys(going)))]
}

func (n *automation) take(x Definition, why *unloaded) {
	def, _ := x.(*automationDefinition)
	if x != nil || why != nil {
		n.startsPaused()
	}
	if def != nil {
		def = n.settled(def)
		if onPings(def.On) {
			n.heardPings.Store(new(true))
		}
	}
	n.installedWith.take(def, why)
}

func (n *automation) rewrote() {
	if n.FromFile.rewrote(); !hasFile(n) {
		n.paused.Store(&pause{})
	}
}

func (n *automation) startsPaused() {
	if n.saved() == nil {
		n.paused.Store(&pause{})
	}
	n.here.Store(new(true))
}

func (n *automation) settle() {
	if def := n.definition.Load(); def != nil {
		n.take(def, nil)
	}
}

func (n *automation) section() string { return n.sectionOf(n.shown()) }

func (n *automation) sectionOf(def *automationDefinition) string {
	if def != nil {
		return def.Section()
	}
	return n.store.section()
}

func (n *automation) wrongIn(def *automationDefinition) *problem.Problem {
	return n.wrongAs(def, n.unloaded.Load(), n.present())
}

func (n *automation) wrongAs(def *automationDefinition, why *unloaded, present bool) *problem.Problem {
	if def == nil {
		p := n.notLoadingAs(why, false)
		p.What = said.T(n.name+" ", p.What)
		if present {
			p.Fix = said.T("fix the file, or `", said.Cmd(Hooks.Name(), "delete", n.name), "`")
		}
		return p
	}
	if def.BadSetting != nil {
		return &problem.Problem{What: said.TextOf(def.BadSetting), Severity: problem.Error}
	}
	return nil
}

func (n *automation) Implies() desired.Says {
	says := itself(n, len(n.going()) > 0).Needing(n.needs()...).Hearing(streamKey + whatsAskedFor)
	if def := n.shown(); def != nil && def.On != nil {
		if of, _ := n.g.streamCalled(def.On.Stream); of != nil && n.g.app.hearsBuiltIn(def.On.Stream) {
			says = says.Hearing(of.Key())
		}
	}
	return says
}

func (n *automation) needs() Dependencies {
	def := n.shown()
	if def == nil {
		return nil
	}
	return dependenciesOf(n.g.app, def.Definition)
}

const rateWindow = time.Hour

var automationRuns = archive.Keep[history.Entry]{Newest: 3, Within: rateWindow, Until: func(e history.Entry) bool { return !stillOpen(e.Run) }, As: func(e history.Entry) history.Entry {
	kept := history.Entry{Run: e.Run, Unpriced: e.Unpriced, Counted: e.Counted}
	if r := e.Result; r != nil {
		kept.Result = &llm.Result{Backend: r.Backend, CostUSD: r.CostUSD}
	}
	return kept
}}

func keepsTime(def *automationDefinition) bool {
	return def.runs() && (def.Config.Schedule != "" || def.Config.Expect.Set())
}

type automation struct {
	installedWith[automationDefinition, *automationDefinition]
	inFlight   value[inFlight]
	settings   value[map[string]string]
	memories   value[memory.List]
	paused     value[pause]
	automator  *Automator
	runsGo     *evaluating.Output[runsGo]
	row        *evaluating.Output[row[HookFacts]]
	gaps       gaps.Log
	waits      waits.Log
	clockPlace ownValue[occurrence.Place]
	ping       value[pingKept]
	pinger     *Sensor
	folderIs   value[folderRead]
	heardPings value[bool]
	here       value[bool]
	waiting    waitingNotices
	unfiled    unsaved
}

func newAutomation(name string) *automation {
	n := &automation{}
	n.store, n.name = Hooks, name
	return n
}

func (n *automation) joined(g *graph) {
	n.FromFile.joined(g)
	runs, err := history.Runs(g.app.Layout.History(), n.name, automationRuns)
	if err != nil {
		logf("%s: its runs can't all be read: %v", n.name, err)
	}
	if n.gaps, err = gaps.Open(g.app.Layout.Gaps(n.name)); err != nil {
		logf("%s: its gaps can't all be read: %v", n.name, err)
	}
	if n.waits, err = waits.Open(g.app.Layout.Waiting(n.name)); err != nil {
		logf("%s: the events that wait for it can't all be read: %v", n.name, err)
	}
	g.tells(n, theRuns, runs, whoeverNamesIt)
	g.tells(n, theGaps, n.gaps, whoeverNamesIt)
	g.tellsWhatMoved(n, "the gaps taken", n.gaps, anyone, n.gaps.Taken)
	n.automator = &Automator{keptRuns: keptRuns{n.name, runs}}
}

func (a *App) runsOf(name string) (*archive.Archive[history.Entry], error) {
	if n := a.graph.automation(name); n != nil {
		return n.automator.runs, nil
	}
	return history.Runs(a.Layout.History(), name, archive.Keep[history.Entry]{})
}

func (a *App) gapsOf(name string) (gaps.Log, error) {
	if n := a.graph.automation(name); n != nil {
		return n.gaps, nil
	}
	return gaps.Open(a.Layout.Gaps(name))
}

func (a *App) runEntry(id string) (*history.Entry, error) {
	hook, _, err := history.Split(id)
	if err != nil {
		return nil, err
	}
	runs, err := a.runsOf(hook)
	if err != nil {
		return nil, err
	}
	return history.Read(runs, id)
}

func (n *automation) runnable() *automationDefinition {
	if def := n.definition.Load(); def.runs() {
		return def
	}
	return nil
}

func (x *automationDefinition) runs() bool { return x != nil && x.BadSetting == nil }

func (n *automation) pausing() *value[pause] { return &n.paused }

func (n *automation) enabled() bool { return hasFile(n) && n.paused.Load() == nil }

func (n *automation) pastRate() *said.Text {
	if p := n.paused.Load(); p != nil {
		return p.PastRate
	}
	return nil
}

type savedAutomation struct {
	savedInstallation
	Paused     *pause            `json:"paused,omitempty"`
	Settings   map[string]string `json:"settings,omitempty"`
	Memories   memory.List       `json:"memories,omitempty"`
	Clock      *occurrence.Place `json:"clock,omitempty"`
	Waiting    []string          `json:"waiting,omitempty"`
	HeardPings *bool             `json:"heardPings,omitempty"`
	Here       *bool             `json:"here,omitempty"`
}

func (n *automation) saved() any {
	v := savedAutomation{savedInstallation: n.kept(), Paused: n.paused.Load(), Settings: n.chosen(), Memories: n.remembered(), Clock: n.place().Kept(), Waiting: n.waiting.ids(), HeardPings: n.heardPings.Load(), Here: n.here.Load()}
	if v.empty() && v.Paused == nil && len(v.Settings) == 0 && len(v.Memories) == 0 && v.Clock == nil && len(v.Waiting) == 0 && v.HeardPings == nil && v.Here == nil {
		return nil
	}
	return v
}

func (n *automation) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedAutomation](states, key)
	n.keep(v.savedInstallation)
	n.paused.Store(v.Paused)
	n.settings.Store(&v.Settings)
	n.memories.Store(&v.Memories)
	n.clockPlace.Store(v.Clock)
	n.waiting.held.Store(&v.Waiting)
	n.heardPings.Store(v.HeardPings)
	n.here.Store(v.Here)
	return err
}

const automationKey = "automation:"

func (n *automation) Key() string { return automationKey + n.name }

func (n *automation) filed(err error) { n.unfiled.saved(n.name+"'s run history", err) }

func (n *automation) waitingNotices() *waitingNotices { return &n.waiting }

func (rd *readiness) Check(ctx context.Context, a *App) {
	if rd.broken() || rd.def.Prompt == nil {
		return
	}
	from := len(rd.found)
	checkPrompt(ctx, a, *rd.def.Prompt, rd)
	for i := from; i < len(rd.found); i++ {
		rd.found[i].On, rd.found[i].Severity, rd.found[i].Opens = rd.node, problem.Error, rd.is.Target
	}
}

func (g *graph) automation(name string) *automation {
	n, _ := g.keptIn(Hooks, name).(*automation)
	return n
}

func (g *graph) automationNamed(name string) (*automation, error) {
	o, err := g.owner(name)
	if err != nil {
		return nil, err
	}
	x, ok := o.(*automation)
	if !ok {
		return nil, fmt.Errorf("%s doesn't run", name)
	}
	return x, nil
}

func (n *automation) place() occurrence.Place {
	if p := n.clockPlace.Load(); p != nil {
		return *p
	}
	return occurrence.Place{}
}

func (n *automation) moveTo(p occurrence.Place) {
	if p != n.place() {
		n.clockPlace.Store(&p)
	}
}

func (n *automation) standsAlone() (RunConfig, bool) {
	def := n.runnable()
	if def == nil {
		return RunConfig{}, false
	}
	return def.Config, def.Config.StandsAlone
}

func (n *automation) gapRan(run runstatus.Run) error {
	if _, alone := n.standsAlone(); !alone && n.runnable() != nil {
		return nil
	}
	return n.gaps.Ended(run)
}

func (n *automation) openGaps(now time.Time) []runstatus.Gap {
	c, alone := n.standsAlone()
	if !alone {
		return []runstatus.Gap{}
	}
	return gaps.Since(n.gaps.Shown(), now.Add(-c.CatchUpWindow))
}

func (n *automation) staleGaps(now time.Time) ([]string, error) {
	def := n.runnable()
	if def == nil {
		return nil, nil
	}
	return n.gaps.Stale(now.Add(-def.Config.gapWindow()))
}

func (n *automation) dropLogs() error { return errors.Join(n.gaps.DropAll(), n.waits.DropAll()) }

func (n *automation) mayRun(def *automationDefinition, dryRun bool) error {
	if p := unusable(n.g.app, def.Definition); p != nil {
		return p.Err()
	}
	if def.BadSetting != nil || (dryRun && !def.Config.DryRunsNeedTrust) {
		return nil
	}
	why, err := n.reviewOf(def).untrusted()
	switch {
	case err != nil:
		return err
	case why.IsZero():
		return nil
	case dryRun:
		return said.Errorf("%s isn't trusted to run, even as a dry run: %s", n.name, why)
	}
	return said.Errorf("%s isn't trusted to run for real: %s (a dry run needs no trust)", n.name, why)
}

func (n *automation) streamPaused() bool {
	def := n.runnable()
	if def == nil || def.On == nil {
		return false
	}
	s := lineTo[*Stream](n)
	return s != nil && !s.enabled()
}
