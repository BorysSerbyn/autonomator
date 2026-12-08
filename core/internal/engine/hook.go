package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/agent"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

// A hook: a prompt or a program run when a watcher prints an event, not on a
// schedule. Its action is a Runnable of either kind (an LLM routine's or a
// program's side, told it runs for events), so everything around a run is
// shared: trust, its turn, keeping awake, stopping, the timeout, run status,
// history and notifications. This file is what a hook adds: what it listens
// for, and what trusting it covers (its trigger too).

// hook is a hook as the engine runs it.
type hook struct {
	h      hooks.Hook
	action Runnable
}

// HookConfig is a hook's effective settings: its action's, and what only a
// hook has.
type HookConfig struct {
	RunConfig
	// Rate is how many runs it may start in any hour.
	Rate  int
	Batch bool
	On    hooks.On
}

// Hooks are every hook, sorted by name, and those that don't load. A name
// a routine or a watcher has too is broken for the hook.
func (a *App) Hooks() ([]Runnable, []Broken, error) {
	set, err := hooks.Load(a.Layout.Hooks())
	if err != nil {
		return nil, nil, err
	}
	partials, err := routines.Load(a.Layout.Routines())
	if err != nil {
		return nil, nil, err
	}
	var out []Runnable
	var broken []Broken
	for _, e := range set.Errors {
		broken = append(broken, Broken{Kind: KindLLM, Name: e.Name, Path: e.Path, Err: e.Err})
	}
	for _, h := range set.Hooks {
		x := a.hookOf(h, partials)
		if why := a.takenElsewhere(h.Name, "hook"); why != "" {
			broken = append(broken, Broken{Kind: x.Kind(), Name: h.Name, Path: h.Path, Err: errors.New(why)})
			continue
		}
		out = append(out, x)
	}
	sort.Slice(broken, func(i, j int) bool { return broken[i].Name < broken[j].Name })
	return out, broken, nil
}

// hookOf is h as a Runnable; set is the routines folder (its partials).
func (a *App) hookOf(h hooks.Hook, set *routines.Set) *hook {
	x := &hook{h: h}
	if h.Prompt != nil {
		if set == nil {
			set = &routines.Set{Partials: map[string]string{}}
		}
		x.action = &llmRoutine{r: *h.Prompt, set: set, event: true}
	} else {
		x.action = &program{p: *h.Program, event: true}
	}
	return x
}

// FindHook is the hook named name.
func (a *App) FindHook(name string) (Runnable, error) {
	all, broken, err := a.Hooks()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(all))
	for _, x := range all {
		if x.Name() == name {
			return x, nil
		}
		names = append(names, x.Name())
	}
	for _, b := range broken {
		if b.Name == name {
			return nil, b
		}
	}
	if why := a.takenElsewhere(name, "hook"); why != "" {
		return nil, fmt.Errorf("no hook %q: %s", name, why)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no hook %q: there are no hooks", name)
	}
	return nil, fmt.Errorf("no hook %q (have: %s)", name, strings.Join(names, ", "))
}

// FindAny is the routine, program or hook named name: what commands that
// take any of them (pause, resume, trust, stop) find.
func (a *App) FindAny(name string) (Runnable, error) {
	if hooks.Exists(a.Layout.Hooks(), name) {
		return a.FindHook(name)
	}
	return a.Find(name)
}

// AsHook is x as a hook, when it is one.
func AsHook(x Runnable) (hooks.Hook, bool) {
	h, ok := x.(*hook)
	if !ok {
		return hooks.Hook{}, false
	}
	return h.h, true
}

// IsHook reports whether a hook has name.
func (a *App) IsHook(name string) bool { return hooks.Exists(a.Layout.Hooks(), name) }

// HookConfig resolves a hook's effective settings.
func (a *App) HookConfig(x Runnable) (HookConfig, error) {
	h, ok := x.(*hook)
	if !ok {
		return HookConfig{}, fmt.Errorf("%s isn't a hook", x.Name())
	}
	c := HookConfig{Batch: h.h.Batch, On: h.h.On}
	var err error
	if c.RunConfig, err = h.runConfig(a); err != nil {
		return c, err
	}
	vals, err := (settings.Store{Path: a.Layout.Config(), Extra: h.h.Settings()}).Values()
	if err != nil {
		return c, err
	}
	c.Rate = vals.Int(h.h.Key("rate"))
	return c, nil
}

func (h *hook) Name() string                 { return h.h.Name }
func (h *hook) Kind() Kind                   { return h.action.Kind() }
func (h *hook) Path() string                 { return h.h.Path }
func (h *hook) Description() string          { return h.h.Description }
func (h *hook) Source() string               { return h.h.Source }
func (h *hook) Settings() []settings.Setting { return h.h.Settings() }

// runConfig: its action's, with no schedule, and its staleness (how old an
// event may be).
func (h *hook) runConfig(a *App) (RunConfig, error) {
	c, err := h.action.runConfig(a)
	if err != nil {
		return c, err
	}
	vals, err := (settings.Store{Path: a.Layout.Config(), Extra: h.h.Settings()}).Values()
	if err != nil {
		return c, err
	}
	c.Schedule = ""
	c.Staleness, err = vals.Duration(h.h.Key("staleness"))
	return c, err
}

// LabeledOn is on with its type's label, as its watcher declares it (none
// when it has no type, its watcher declares none, or there's no such
// watcher).
func (a *App) LabeledOn(on hooks.On) hooks.On {
	on.Label = ""
	if on.Type == "" {
		return on
	}
	if w, err := a.FindWatcher(on.Watcher); err == nil {
		on.Label, _ = w.Label(on.Type)
	}
	return on
}

// CheckOn says why a hook can't listen for on (nil when it can): its type
// isn't one of the events its watcher declares. Adding or updating a hook
// refuses it; a watcher changed later makes it the hook's problem. A
// watcher that's missing or doesn't load, or declares no events, takes any
// type (what's wrong with it is the hook's problem, when it's on).
func (a *App) CheckOn(on hooks.On) error {
	w, err := a.FindWatcher(on.Watcher)
	if err != nil || on.Type == "" || w.Declares(on.Type) {
		return nil
	}
	return fmt.Errorf("on.type %s isn't one of the events the watcher %s prints: it declares %s", on.Type, on.Watcher, declaredText(w))
}

// declaredText is the events a watcher declares, in words: "key.home (Home
// key pressed), key.end (End key pressed)".
func declaredText(w watchers.Watcher) string {
	parts := make([]string, len(w.Events))
	for i, e := range w.Events {
		parts[i] = e.Type + " (" + e.Label + ")"
	}
	return strings.Join(parts, ", ")
}

// WatcherEvent is an event a watcher declares, with the hooks that act on
// it.
type WatcherEvent struct {
	Type string `json:"type"`
	// Label is what it means, in words ("End key pressed").
	Label string `json:"label"`
	// Hooks are the hooks that act on it: those listening for its type, and
	// those listening for every type.
	Hooks []string `json:"hooks"`
}

// WatcherEvents are the events w declares, in its order, each with the
// hooks among all that act on it.
func WatcherEvents(w watchers.Watcher, all []Runnable) []WatcherEvent {
	out := make([]WatcherEvent, 0, len(w.Events))
	for _, e := range w.Events {
		ev := WatcherEvent{Type: e.Type, Label: e.Label, Hooks: []string{}}
		for _, x := range all {
			if h, ok := AsHook(x); ok && h.On.Watcher == w.Name && h.On.Matches(e.Type) {
				ev.Hooks = append(ev.Hooks, h.Name)
			}
		}
		out = append(out, ev)
	}
	return out
}

// WatcherHint is a nudge about how a watcher is written that doesn't keep
// it from running ("" when there's none): one written before watchers
// declared their events works as it did, printing any type.
func WatcherHint(w watchers.Watcher) string {
	if w.Declared() {
		return ""
	}
	return "it doesn't declare the events it prints: list them under events in its " + watchers.DescriptionFile +
		" (like key.end: End key pressed), so hooks pick from them and say what each means"
}

// problems: its action's, and what keeps it from hearing its events (see
// listening).
func (h *hook) problems(a *App) []Problem {
	return append(h.action.problems(a), a.listening(h.h, true)...)
}

// listening is what keeps a hook from hearing its watcher's events: no such
// watcher, one that doesn't load or doesn't print its type, isn't trusted or
// is paused, and (failing) one whose polls fail or whose stream keeps ending.
func (a *App) listening(h hooks.Hook, failing bool) []Problem {
	w := h.On.Watcher
	set, err := watchers.Load(a.Layout.Watchers())
	if err != nil {
		return []Problem{{Text: err.Error()}}
	}
	found, ok := set.Find(w)
	if !ok {
		for _, e := range set.Errors {
			if e.Name == w {
				return []Problem{{Text: fmt.Sprintf("its watcher %s doesn't load: %v", w, e.Err)}}
			}
		}
		return []Problem{{Text: "it listens to " + w + ", which isn't a watcher",
			Fix: product.Command + " watchers add " + w + " --from <folder>/" + watchers.DescriptionFile}}
	}
	if err := a.CheckOn(h.On); err != nil {
		return []Problem{{Text: fmt.Sprintf("it listens for %s, which its watcher %s doesn't print (it declares %s)", h.On.Type, w, declaredText(found)),
			Fix: "edit on.type in its file to one of them and `" + product.Command + " hooks update " + h.Name + " --from <file>`"}}
	}
	why, err := a.WatcherUntrusted(found)
	switch {
	case err != nil:
		return []Problem{{Text: err.Error()}}
	case why != "":
		return []Problem{{Text: "its watcher " + w + " isn't trusted (" + why + ")", Watcher: w, Trust: true,
			Fix: product.Command + " hooks trust " + h.Name + " (it trusts its watcher too)"}}
	}
	if on, err := a.WatcherEnabled(found); err == nil && !on {
		return []Problem{{Text: "its watcher " + w + " is paused", Watcher: w, Fix: product.Command + " watchers resume " + w}}
	}
	if failing {
		if st, err := watchers.LoadState(a.Layout.WatcherState()); err == nil {
			if ws := st.Watchers[w]; ws != nil && ws.Error != "" {
				return []Problem{{Text: "its watcher " + w + " is failing: " + ws.Error, Watcher: w}}
			}
		}
	}
	return nil
}

func (h *hook) check(ctx context.Context, a *App, rd *Readiness) { h.action.check(ctx, a, rd) }

func (h *hook) reaches(a *App) []string { return h.action.reaches(a) }

// needs: its action's (a prompt's plugins', or its program's) and its
// watcher's.
func (h *hook) needs(a *App) []need {
	out := h.action.needs(a)
	if w, err := a.FindWatcher(h.h.On.Watcher); err == nil {
		out = append(out, watcherNeeds(w)...)
	}
	return out
}

// approval: its action's, and its trigger: another watcher or event type,
// or batching, needs another review.
func (h *hook) approval(a *App) (trust.Approval, error) {
	ap, err := h.action.approval(a)
	if err != nil {
		return ap, err
	}
	ap.Trigger = &trust.Trigger{Watcher: h.h.On.Watcher, Type: h.h.On.Type, Batch: h.h.Batch}
	return ap, nil
}

func (h *hook) run(ctx context.Context, a *App, rc runContext) (*RunResult, error) {
	if len(occurrenceEvents(rc.occ)) == 0 {
		return &RunResult{Kind: h.Kind()}, errors.New("a hook runs for an event, and this run has none")
	}
	return h.action.run(ctx, a, rc)
}

// MaxBatch is the most events one batch run gets: the latest ones.
const MaxBatch = 100

// EventOccurrence is a hook's run for events, fired by trig (occurrence.Event,
// or occurrence.Manual for a sample fired by hand): it's for the latest one's
// time, and identified by it.
func EventOccurrence(trig string, evs ...watchers.Event) occurrence.Occurrence {
	if len(evs) > MaxBatch {
		evs = evs[len(evs)-MaxBatch:]
	}
	last := evs[len(evs)-1]
	at := last.At
	for _, e := range evs {
		if e.At.After(at) {
			at = e.At
		}
	}
	return occurrence.Occurrence{Trigger: trig, ID: trig + ":" + last.Watcher + ":" + last.ID, At: at,
		Data: map[string]any{"events": evs}}
}

// mergeEvents folds a later occurrence's events into one waiting (a hook
// that batches).
func mergeEvents(waiting, next occurrence.Occurrence) occurrence.Occurrence {
	return EventOccurrence(waiting.Trigger, append(occurrenceEvents(waiting), occurrenceEvents(next)...)...)
}

// occurrenceEvents are the events an occurrence carries (a hook's run's).
func occurrenceEvents(occ occurrence.Occurrence) []watchers.Event {
	evs, _ := occ.Data["events"].([]watchers.Event)
	return evs
}

// keepFresh is the occurrence with only its events no older than staleness
// at now (ok false when none is left).
func keepFresh(occ occurrence.Occurrence, staleness time.Duration, now time.Time) (occurrence.Occurrence, bool) {
	var fresh []watchers.Event
	for _, e := range occurrenceEvents(occ) {
		if _, stale := occurrence.Stale(e.At, now, staleness); !stale {
			fresh = append(fresh, e)
		}
	}
	if len(fresh) == 0 {
		return occ, false
	}
	return EventOccurrence(occ.Trigger, fresh...), true
}

// Fire runs a hook for an event given by hand (a sample: `hooks fire`), as a
// watcher's would, but now and whatever its staleness and rate.
func (a *App) Fire(ctx context.Context, x Runnable, ev watchers.Event, o RunOptions) (*RunResult, error) {
	ev, err := a.fired(x, ev)
	if err != nil {
		return nil, err
	}
	o.Occurrence = EventOccurrence(occurrence.Manual, ev)
	return a.Run(ctx, x, o)
}

// CheckFire is why x can't be fired with ev now, before it's started.
func (a *App) CheckFire(x Runnable, ev watchers.Event, dryRun bool) error {
	if _, err := a.fired(x, ev); err != nil {
		return err
	}
	return a.CheckRun(x, dryRun)
}

func (a *App) fired(x Runnable, ev watchers.Event) (watchers.Event, error) {
	if _, ok := x.(*hook); !ok {
		return ev, fmt.Errorf("%s isn't a hook", x.Name())
	}
	if ev.Watcher == "" {
		h, _ := AsHook(x)
		ev.Watcher = h.On.Watcher
	}
	// As the watcher's would be: one of a type it doesn't print is dropped.
	if w, err := a.FindWatcher(ev.Watcher); err == nil && !w.Declares(ev.Type) {
		return ev, fmt.Errorf("the watcher %s doesn't print %s events: it declares %s", w.Name, ev.Type, declaredText(w))
	}
	return ev, nil
}

// takenElsewhere says what else has name ("" when nothing does) besides
// what (routine, hook or watcher): names are unique across routines,
// programs, hooks and watchers, so runs, trust and settings never mix them up.
func (a *App) takenElsewhere(name, what string) string {
	if what != "hook" && hooks.Exists(a.Layout.Hooks(), name) {
		return fmt.Sprintf("a hook named %q already exists", name)
	}
	if what != "watcher" && watchers.Exists(a.Layout.Watchers(), name) {
		return fmt.Sprintf("a watcher named %q already exists", name)
	}
	if what != "routine" {
		if why := a.routineNameTaken(name); why != "" {
			return why
		}
	}
	return ""
}

// WriteBuiltins are the built-in tools among names that can change
// something, on the configured backend (any it doesn't know may).
func (a *App) WriteBuiltins(names []string) []string {
	var set *agent.BuiltinSet
	if def, err := a.BackendDef(); err == nil {
		set = def.Builtins
	}
	var out []string
	for _, n := range names {
		readOnly := false
		if set != nil {
			for _, t := range set.Tools {
				if t.Name == n {
					readOnly = t.ReadOnly
				}
			}
		}
		if !readOnly {
			out = append(out, n)
		}
	}
	return out
}
