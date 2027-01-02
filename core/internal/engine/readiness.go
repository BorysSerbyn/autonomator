package engine

import (
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type readiness struct {
	Config RunConfig
	Tools  []mcp.Tool

	node       *automation
	def        *automationDefinition
	enabled    bool
	wrong      *problem.Problem
	is         *statustree.Status
	shown      automationShown
	found      []problem.Problem
	untrusted  []problem.Problem
	notTakenIn error
}

func (rd readiness) Problems() []problem.Problem { return problem.Errors(rd.found) }

func (rd readiness) Err() error {
	if ps := rd.Problems(); len(ps) > 0 {
		return ps[0].Err()
	}
	return nil
}

func (rd readiness) broken() bool { return rd.wrong != nil }

func (rd readiness) isOn() bool {
	return rd.enabled && !rd.broken() && rd.notTakenIn == nil && len(rd.untrusted) == 0
}

func (rd readiness) keepsItFromRunning() []problem.Problem {
	return problem.EachOnce(append(rd.lacksItself(), statustree.AllRed(rd.is.Below...)...))
}

func (rd readiness) lacksItself() []problem.Problem {
	return problem.Errors(slices.Concat(rd.shown.notRead(rd.is), rd.is.ItsOwn(rd.shown.lacksItself), rd.is.Combined))
}

func (n *automation) whileOn() *automationDefinition {
	if is := evaluating.Now(n.set); is.listens() {
		return is.def
	}
	return nil
}

func (n *automation) whyOff(is automationSet) (why string, stays bool) {
	settled := !n.isToTakeAgain()
	stays = settled && n.g.clock().read().at.After(n.taken.Load().at)
	switch {
	case !is.installed:
		return "it was deleted", settled
	case !is.enabled:
		return "it was paused", true
	case is.wrong != nil:
		return "its file stopped loading", stays
	case is.untrusted != nil:
		return "it lost its trust", stays
	}
	return "", false
}

func (n *automation) itsHooks(yield func(Hook) bool) {
	if yield(n.automator) {
		n.tending.itsHooks(yield)
	}
}

func (n *automation) listens() bool { return n.whileOn() != nil }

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
	rd.node, rd.notTakenIn = n, n.g.needsTakenIn(n)
	return rd
}

func (n *automation) present() bool { return hasFile(n) || n.gone() }

func (n *automation) belowTheApp() placeBelowTheApp { return amongMyAutomations.onlyIf(n.present()) }

type runningVersion struct {
	run string
	def *automationDefinition
}

func (n *automation) goesWith() *runningVersion {
	work, line := n.g.disp.GoesAs(n.name)
	if r, does := work.(interface {
		goesWith() *automationDefinition
	}); does && line != nil && line.Outcome == runstatus.OutcomeRunning {
		return &runningVersion{line.ID, r.goesWith()}
	}
	return nil
}

func (n *automation) gone() bool { return !hasFile(n) && n.goesWith() != nil }

func (n *automation) shown() *automationDefinition {
	return shownOf(n.definition.Load(), n.gone(), n.goesWith())
}

func shownOf(def *automationDefinition, gone bool, going *runningVersion) *automationDefinition {
	if gone {
		return going.def
	}
	return def
}

func (n *automation) take(w state.Write, x Definition, why *unloaded) {
	def, _ := x.(*automationDefinition)
	if x != nil || why != nil {
		n.startsPaused(w)
	}
	if def != nil {
		def = n.settled(n.g.app, def)
		if onPings(def.On) {
			n.heardPings.Store(w, new(true))
		}
	}
	n.installedWith.take(w, def, why)
}

func (n *automation) rewrote(w state.Write) {
	if n.FromFile.rewrote(w); !hasFile(n) {
		n.paused.Store(w, &pause{})
	}
}

func (n *automation) startsPaused(w state.Write) {
	if n.saved() == nil {
		n.paused.Store(w, &pause{})
	}
	n.here.Store(w, new(true))
}

func (n *automation) settle(w state.Write) {
	if def := n.definition.Load(); def != nil {
		n.take(w, def, nil)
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
	says := itself(n, len(n.itsJobs()) > 0).Needing(n.saysItNeeds()...).Hearing(streamKey + whatsAskedFor).Needing(desired.Line{To: configKey})
	for _, part := range whatComesTo(automationKey) {
		says = says.Needing(desired.Line{To: part + n.name})
	}
	if def := n.shown(); def != nil && def.On != nil {
		if of, _ := n.g.streamCalled(def.On.Stream); of != nil && n.g.app.hearsBuiltIn(def.On.Stream) {
			says = says.Hearing(of.Key())
		}
	}
	return says
}

func (n *automation) saysItNeeds() Dependencies {
	def := n.shown()
	if def == nil {
		return nil
	}
	needs := slices.Concat(actionDependencies(def.Definition), whatItReliesOn(def.Definition), triggerDependencies(n.g.app, def.Definition))
	if on := n.g.firstUsable(def.providers()); on != nil {
		needs.Add(on.Key(), false)
	}
	return needs
}

func (n *automation) actionNeeds(def *automationDefinition) Dependencies {
	return actionNeeds(def, itsProviderAmong(n.lines.Load()).provider)
}

func actionNeeds(def *automationDefinition, provider string) (needs Dependencies) {
	needs = actionDependencies(def.Definition)
	if provider != "" {
		needs.Add(providerKey+provider, false)
	}
	return needs
}

type automation struct {
	installedWith[automationDefinition, *automationDefinition]
	settings   state.Value[map[string]string]
	memories   state.Value[memory.List]
	paused     state.Value[pause]
	automator  *Automator
	runsMissed *Actuator
	runsGaps   *Actuator
	set        *evaluating.Output[automationSet]
	runsGo     *evaluating.Output[runsGo]
	row        *evaluating.Output[row[HookFacts]]
	ping       state.Value[pingKept]
	folderIs   state.Value[folderRead]
	heardPings state.Value[bool]
	here       state.Value[bool]
	waiting    waitingNotices
	onSince    state.Value[occurrence.OnSince]
	owedLast   owedLast
	heldBack   state.Value[time.Time]
	told       state.Value[toldOfGaps]
	caughtUp   state.Value[caughtUp]
}

func newAutomation(name string) *automation {
	n := &automation{}
	n.store, n.name = Hooks, name
	return n
}

func (n *automation) joined(g *graph) {
	n.FromFile.joined(g)
	n.automator = &Automator{kind: sequencer.Automator, does: deed{name: n.name}}
}

func (a *App) runsOf(name string) (archive.ReadOnly[history.Entry], error) {
	if n := known(a.graph, &runHistory{name: name}); n != nil {
		return n.runs(), nil
	}
	return history.Runs(a.Layout.History(), name, archive.Keep[history.Entry]{})
}

func (a *App) runEntry(id string) (*history.Entry, error) {
	hook, _, err := history.Split(id)
	if err != nil {
		return nil, err
	}
	if n := a.graph.automation(hook); n != nil {
		for _, r := range n.itsJobs() {
			if r.ID == id {
				return new(r.Shown()), nil
			}
		}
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

func (n *automation) pausing() *state.Value[pause] { return &n.paused }

func (n *automation) enabled() bool { return hasFile(n) && n.paused.Load() == nil }

func (n *automation) pastRate() *said.Text {
	if p := n.paused.Load(); p != nil {
		return p.PastRate
	}
	return nil
}

const stillOwes = "still owes"

type owedLast struct{ state.NamedValue[time.Time] }

func (*owedLast) Called() string { return stillOwes }

type savedAutomation struct {
	savedInstallation
	Paused     *pause              `json:"paused,omitempty"`
	Settings   map[string]string   `json:"settings,omitempty"`
	Memories   memory.List         `json:"memories,omitempty"`
	Waiting    []string            `json:"waiting,omitempty"`
	HeardPings *bool               `json:"heardPings,omitempty"`
	Here       *bool               `json:"here,omitempty"`
	OnSince    *occurrence.OnSince `json:"onSince,omitempty"`
	Gaps       *toldOfGaps         `json:"gaps,omitempty"`
}

func (n *automation) saved() any {
	v := savedAutomation{savedInstallation: n.kept(), Paused: n.paused.Load(), Settings: n.chosen(), Memories: n.remembered(), Waiting: n.waiting.ids(), HeardPings: n.heardPings.Load(), Here: n.here.Load(), OnSince: n.onSince.Load()}
	if told := n.toldOfGaps(); !told.empty() {
		v.Gaps = &told
	}
	if v.empty() && v.Paused == nil && len(v.Settings) == 0 && len(v.Memories) == 0 && len(v.Waiting) == 0 && v.HeardPings == nil && v.Here == nil && v.OnSince == nil && v.Gaps == nil {
		return nil
	}
	return v
}

func (n *automation) restore(w state.Write, states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedAutomation](states, key)
	n.keep(w, v.savedInstallation)
	n.paused.Store(w, v.Paused)
	n.settings.Store(w, &v.Settings)
	n.memories.Store(w, &v.Memories)
	n.waiting.held.Store(w, &v.Waiting)
	n.heardPings.Store(w, v.HeardPings)
	n.here.Store(w, v.Here)
	n.onSince.Store(w, v.OnSince)
	n.told.Store(w, v.Gaps)
	return err
}

const automationKey = "automation:"

func (n *automation) Key() string { return automationKey + n.name }

func (n *automation) waitingNotices() *waitingNotices { return &n.waiting }

func (rd *readiness) Check() {
	if rd.broken() || rd.def.Prompt == nil {
		return
	}
	from := len(rd.found)
	checkPrompt(rd)
	for i := from; i < len(rd.found); i++ {
		rd.found[i].On, rd.found[i].Severity, rd.found[i].Opens = rd.node, problem.Error, rd.is.Target
	}
}

func (g *graph) automation(name string) *automation {
	n, _ := g.keptIn(Hooks, name).(*automation)
	return n
}

func errNotInstalled(name string) error { return fmt.Errorf("%s isn't installed", name) }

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

func (n *automation) standsAlone() (RunConfig, bool) {
	def := n.runnable()
	if def == nil {
		return RunConfig{}, false
	}
	return def.Config, def.Config.StandsAlone
}

func (n *automation) mayRun(def *automationDefinition, dryRun bool) error {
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
