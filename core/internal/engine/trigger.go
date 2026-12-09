package engine

import (
	"errors"
	"fmt"
	"iter"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/schedule"
	"github.com/BorysSerbyn/autonomator/core/internal/scheduler"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

// Trigger is what sets a Hook off: its schedule (a routine's or a
// program's, from the clock: the scheduler) or a watcher's events (a
// hook's: see events.go).
type Trigger interface {
	Listens() *hooks.On
	Batches() bool
	InHooks() bool
	TurnOn(a *App, name string, c RunConfig) (can bool, ask, done string)
	Replay(on occurrence.Routine, to time.Time) (iter.Seq[occurrence.Occurrence], bool)

	config(vals settings.Values, c *RunConfig) error
	plan(p *pass, a *App, x *Hook, rd Readiness)
	approval() *trust.Trigger
	problems(a *App, failing bool) []Problem
	needs(a *App) []need
	signIns() []SignInNeed
	check(occ occurrence.Occurrence) error
	prompt(source string, occ occurrence.Occurrence) (string, map[string]any, map[string]any)
	stdin(occ occurrence.Occurrence) (string, error)
	admit(e *events, a *App, x *Hook, c RunConfig, d dispatch.Due) (occurrence.Occurrence, bool)
	overflowed(e *events, a *App, x *Hook, c RunConfig, occ occurrence.Occurrence)
	missed(occ occurrence.Occurrence, late time.Duration) string
	fire(a *App, name string, ev watchers.Event) (watchers.Event, error)
	needsTurnOn(a *App, c RunConfig) bool
	turnOnStep(a *App, x *Hook, c RunConfig) (SetupStep, bool, error)
	WriteWarning(writes []string) string
}

type clock struct{}

func (clock) Listens() *hooks.On                                                { return nil }
func (clock) Batches() bool                                                     { return false }
func (clock) InHooks() bool                                                     { return false }
func (clock) config(settings.Values, *RunConfig) error                          { return nil }
func (clock) approval() *trust.Trigger                                          { return nil }
func (clock) problems(*App, bool) []Problem                                     { return nil }
func (clock) needs(*App) []need                                                 { return nil }
func (clock) signIns() []SignInNeed                                             { return nil }
func (clock) check(occurrence.Occurrence) error                                 { return nil }
func (clock) stdin(occurrence.Occurrence) (string, error)                       { return "", nil }
func (clock) WriteWarning([]string) string                                      { return "" }
func (clock) overflowed(*events, *App, *Hook, RunConfig, occurrence.Occurrence) {}

func (clock) Replay(on occurrence.Routine, to time.Time) (iter.Seq[occurrence.Occurrence], bool) {
	return on.Past(to), true
}

func (clock) TurnOn(_ *App, name string, c RunConfig) (bool, string, string) {
	return !c.Enabled && c.Schedule != "", "run it on its schedule (" + schedule.Text(c.Schedule) + ")",
		"Resumed " + name + ": it runs on its schedule"
}

func (clock) needsTurnOn(_ *App, c RunConfig) bool { return !c.Enabled && c.Schedule != "" }

func (clock) plan(p *pass, _ *App, x *Hook, rd Readiness) {
	c := rd.Config
	if problem := scheduleProblem(rd); problem != "" {
		waiting := OnlyTrust(rd.All())
		p.setups[x.Name()] = runstatus.Setup{Enabled: true, Problem: problem, TurnOn: waiting}
		if !waiting {
			return
		}
		c.Enabled = false
		p.jobs = append(p.jobs, job(x, c))
		return
	}
	setup := runstatus.Setup{Enabled: c.Enabled}
	if c.Enabled {
		if next, err := occurrence.Next(c.Schedule, p.now); err == nil {
			setup.NextRunAt = &next.At
		}
	}
	p.setups[x.Name()] = setup
	p.jobs = append(p.jobs, job(x, c))
}

func (clock) prompt(source string, occ occurrence.Occurrence) (string, map[string]any, map[string]any) {
	in := routines.Inputs(occ)
	return source, in, in
}

func (clock) admit(_ *events, _ *App, _ *Hook, _ RunConfig, d dispatch.Due) (occurrence.Occurrence, bool) {
	return d.Occurrence, true
}

func (clock) missed(occ occurrence.Occurrence, late time.Duration) string {
	return fmt.Sprintf("not run at %s (computer asleep or off?); %s late is past the staleness window",
		occ.At.Format("Mon 15:04"), late.Round(time.Minute))
}

func (clock) fire(_ *App, name string, ev watchers.Event) (watchers.Event, error) {
	return ev, fmt.Errorf("%s isn't a hook", name)
}

func (clock) turnOnStep(a *App, x *Hook, c RunConfig) (SetupStep, bool, error) {
	why, _, err := a.TrustProblem(x)
	if err != nil {
		return SetupStep{}, false, err
	}
	name, words := x.Name(), schedule.Text(c.Schedule)
	paused := c.Schedule != "" && !c.Enabled
	st := SetupStep{Step: StepTurnOn, Subject: name, Title: "Turn on " + name, Done: why == "" && !paused,
		Commands: []string{product.Command + " routines trust " + name + " --yes --resume"}}
	switch {
	case why != "":
		st.Status = Capitalize(why)
		st.Ask = "Trust " + name + " to run for real with what it can reach"
		switch {
		case paused:
			st.Status += "; paused (" + words + ")"
			st.Ask += ", and run it on its schedule (" + words + ")"
		case c.Schedule != "":
			st.Status += ", so it can't run on its schedule (" + words + ")"
		}
		st.Ask += "?"
		st.Commands = append([]string{product.Command + " routines trust " + name + " --check --json   # show me what it can reach before asking"}, st.Commands...)
	case paused:
		st.Optional = true
		st.Status = "Trusted, but paused: it doesn't run on its schedule (" + words + ")"
		st.Ask = "Run " + name + " on its schedule (" + words + ")?"
	case c.Schedule != "":
		st.Status = "Trusted; runs on its schedule: " + words
	default:
		st.Status = "Trusted; it has no schedule, so it runs when started"
	}
	return st, true, nil
}

type on struct{ h hooks.Hook }

func (t *on) Name() string                 { return t.h.Name }
func (t *on) Path() string                 { return t.h.Path }
func (t *on) Description() string          { return t.h.Description }
func (t *on) Source() string               { return t.h.Source }
func (t *on) Settings() []settings.Setting { return t.h.Settings() }
func (t *on) Store() *Store                { return hookStore }
func (t *on) Listens() *hooks.On           { return &t.h.On }
func (t *on) Batches() bool                { return t.h.Batch }
func (t *on) InHooks() bool                { return true }
func (t *on) signIns() []SignInNeed        { return []SignInNeed{{t.h.On.Watcher, watcherStore.Noun}} }

func (t *on) config(vals settings.Values, c *RunConfig) error {
	c.Schedule, c.Rate = "", vals.Int(t.h.Key("rate"))
	var err error
	c.Staleness, err = vals.Duration(t.h.Key("staleness"))
	return err
}

func (t *on) Replay(occurrence.Routine, time.Time) (iter.Seq[occurrence.Occurrence], bool) {
	return nil, false
}

func (t *on) TurnOn(a *App, name string, c RunConfig) (bool, string, string) {
	when := a.LabeledOn(t.h.On).String()
	return !c.Enabled, "turn it on (it runs when " + when + ")", "Turned " + name + " on: it runs when " + when
}

func (t *on) needsTurnOn(a *App, c RunConfig) bool {
	if !c.Enabled {
		return true
	}
	w := a.HookWatcherReview(t.h.On.Watcher)
	return w.Watcher != nil && !w.Trusted
}

func (t *on) approval() *trust.Trigger {
	return &trust.Trigger{Watcher: t.h.On.Watcher, Type: t.h.On.Type, Batch: t.h.Batch}
}

func (t *on) problems(a *App, failing bool) []Problem { return a.listening(t.h, failing) }

func (t *on) needs(a *App) []need {
	if w, err := a.FindWatcher(t.h.On.Watcher); err == nil {
		return WatcherItem(w).needs(a)
	}
	return nil
}

func (t *on) check(occ occurrence.Occurrence) error {
	if len(hooks.EventsOf(occ)) == 0 {
		return errors.New("a hook runs for an event, and this run has none")
	}
	return nil
}

func (t *on) prompt(source string, occ occurrence.Occurrence) (string, map[string]any, map[string]any) {
	src, in := withEvents(source, occ)
	return src, in, routines.Inputs(withoutData(occ))
}

func (t *on) stdin(occ occurrence.Occurrence) (string, error) { return eventFile(occ) }

func (t *on) plan(p *pass, a *App, x *Hook, rd Readiness) {
	setup := runstatus.Setup{Hook: true, Enabled: rd.Config.Enabled, Watcher: t.h.On.Watcher}
	switch {
	case rd.ConfigErr != nil:
		setup.Enabled, setup.Problem = true, rd.ConfigErr.Error()
	case rd.Config.Enabled:
		var own, watcher []string
		for _, pr := range rd.All() {
			if about := pr.AboutWatcher(); about != "" {
				watcher = append(watcher, about)
			} else {
				own = append(own, pr.Text)
			}
		}
		setup.Problem, setup.WatcherProblem = strings.Join(own, "; "), strings.Join(watcher, "; ")
		setup.TurnOn = OnlyTrust(rd.All())
	}
	p.setups[x.Name()] = setup
	if rd.ConfigErr != nil {
		return
	}
	p.jobs = append(p.jobs, job(x, rd.Config))
	if t.hears(a, x, rd.Config) {
		w := t.h.On.Watcher
		p.listening[w] = append(p.listening[w], listener{t: t, staleness: rd.Config.Staleness, parallel: !rd.Config.Queued})
	}
}

func (t *on) hears(a *App, x *Hook, c RunConfig) bool {
	if !c.Enabled {
		return false
	}
	if why, err := a.Untrusted(x); err != nil || why != "" {
		return false
	}
	return len(x.action.problems(a)) == 0 && len(t.problems(a, false)) == 0 && !blocked(a.merged(x.action.needs(a)))
}

func (t *on) due(l listener, ev watchers.Event) dispatch.Due {
	d := dispatch.Due{Target: t.h.Name, Occurrence: hooks.Occurrence(occurrence.Event, ev), Staleness: l.staleness, Parallel: l.parallel}
	if t.h.Batch {
		d.Merge = hooks.Merge
	}
	return d
}

func (t *on) admit(e *events, a *App, x *Hook, c RunConfig, d dispatch.Due) (occurrence.Occurrence, bool) {
	name, occ := d.Target, d.Occurrence
	fresh, stale := hooks.Split(occ, c.Staleness, time.Now())
	if len(stale) > 0 {
		recordMissed(a, x, name, hooks.Occurrence(occ.Trigger, stale...), droppedRun("not run: it went stale waiting for its turn"))
	}
	if len(fresh) == 0 {
		logf("%s: dropped %s: it went stale waiting for its turn", name, occ.ID)
		return occ, false
	}
	occ = hooks.Occurrence(occ.Trigger, fresh...)
	switch adm, n := e.limit.Admit(name, c.Rate, time.Now()); adm {
	case dispatch.OverRate:
		logf("%s: dropped %s: it already ran %d times in the last hour (its rate)", name, occ.ID, c.Rate)
		recordMissed(a, x, name, occ, droppedRun(fmt.Sprintf("not run: it already ran %d times in the last hour (its rate)", c.Rate)))
		return occ, false
	case dispatch.Pause:
		e.pause(a, x, occ, n, c.Rate, "; its action may be setting it off again (a loop)")
		return occ, false
	}
	return occ, true
}

func (t *on) overflowed(e *events, a *App, x *Hook, c RunConfig, occ occurrence.Occurrence) {
	if adm, n := e.limit.Admit(x.Name(), c.Rate, time.Now()); adm == dispatch.Pause {
		e.pause(a, x, occ, n, c.Rate, "")
	}
}

func (t *on) missed(_ occurrence.Occurrence, late time.Duration) string {
	return fmt.Sprintf("not run: it waited for its turn until %s late, past its staleness", late.Round(time.Second))
}

func (t *on) fire(a *App, _ string, ev watchers.Event) (watchers.Event, error) {
	if ev.Watcher == "" {
		ev.Watcher = t.h.On.Watcher
	}
	if w, err := a.FindWatcher(ev.Watcher); err == nil && !w.Declares(ev.Type) {
		return ev, fmt.Errorf("the watcher %s doesn't print %s events: it declares %s", w.Name, ev.Type, declaredText(w))
	}
	return ev, nil
}

func (t *on) turnOnStep(a *App, x *Hook, _ RunConfig) (SetupStep, bool, error) {
	var why []string
	if u, err := a.Untrusted(x); err == nil && u != "" {
		why = append(why, u)
	}
	w := t.h.On.Watcher
	if r := a.HookWatcherReview(w); r.Watcher != nil && !r.Trusted {
		why = append(why, "its watcher "+w+" isn't trusted ("+r.Untrusted+")")
	}
	if len(why) == 0 {
		return SetupStep{}, false, nil
	}
	name := x.Name()
	return SetupStep{Step: StepTurnOn, Subject: name, Hook: true, Title: "Turn on " + name,
		Status: Capitalize(strings.Join(why, "; ")),
		Ask:    "Trust " + name + " (and its watcher, if it isn't trusted) to run when its events come?",
		Commands: []string{
			product.Command + " hooks trust " + name + " --check --json   # show me what it acts on and can reach before asking",
			product.Command + " hooks trust " + name + " --yes --resume",
		}}, true, nil
}

func (t *on) WriteWarning(writes []string) string {
	if len(writes) == 0 {
		return ""
	}
	return fmt.Sprintf("it can write (%s) and acts on outside event data: an event "+
		"from %s could try to steer what it writes. Its prompt gets the data marked untrusted, but if it needn't "+
		"write, read-only tools are safer; or let a program act on it", strings.Join(writes, ", "), t.h.On.Watcher)
}

func hookOf(h hooks.Hook, set *routines.Set) *Hook {
	t := &on{h: h}
	x := &Hook{Trigger: t, file: t}
	if h.Prompt != nil {
		if set == nil {
			set = &routines.Set{Partials: map[string]string{}}
		}
		x.action = &llmRoutine{r: *h.Prompt, set: set}
	} else {
		x.action = &program{p: *h.Program}
	}
	return x
}

func job(x *Hook, c RunConfig) scheduler.Job {
	return scheduler.Job{Name: x.Name(), Enabled: c.Enabled, Schedule: c.Schedule, Staleness: c.Staleness, Parallel: !c.Queued,
		Window: c.CatchUpWindow, StandsAlone: c.StandsAlone}
}
