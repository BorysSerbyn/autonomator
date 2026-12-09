package engine

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

// Trigger is what sets a Hook off: its schedule (a routine's or a
// program's, from the clock: the scheduler) or a watcher's events (a
// hook's: see events.go).
type Trigger interface {
	// watcher is the watcher it listens to ("" for a schedule).
	watcher() string
	// config changes c, its action's settings, as it has them, and adds
	// what only it has (what it listens for even when they don't resolve).
	config(a *App, c *HookConfig) error
	// Replay is its occurrences while it was on (on, as the scheduler
	// recorded it), newest first, up to to; false when they can't be worked
	// out again (a watcher's events are known only from their records).
	Replay(on occurrence.Routine, to time.Time) (iter.Seq[occurrence.Occurrence], bool)
	// approval is what trusting it approves (nil: nothing of its own).
	approval() *trust.Trigger
	// problems keep it from setting its hook off (failing: a watcher's
	// failure counts too).
	problems(a *App, failing bool) []Problem
	needs(a *App) []need
	// check is why a run for occ can't be (nil when it can).
	check(occ occurrence.Occurrence) error
}

// HookConfig is a hook's effective settings: its action's, and what only
// its trigger has.
type HookConfig struct {
	RunConfig
	// Rate is how many runs it may start in any hour (0: no limit, a
	// schedule's).
	Rate  int
	Batch bool
	On    hooks.On
}

// HookConfig resolves x's effective settings, its trigger's too.
func (a *App) HookConfig(x *Hook) (c HookConfig, err error) {
	c.RunConfig, err = x.action.runConfig(a)
	if terr := x.trigger.config(a, &c); err == nil {
		err = terr
	}
	return c, err
}

// clock is a routine's or a program's trigger: its schedule (in its own
// settings; none: run by hand only), whose occurrences the clock makes.
type clock struct{}

func (clock) watcher() string                   { return "" }
func (clock) config(*App, *HookConfig) error    { return nil }
func (clock) approval() *trust.Trigger          { return nil }
func (clock) problems(*App, bool) []Problem     { return nil }
func (clock) needs(*App) []need                 { return nil }
func (clock) check(occurrence.Occurrence) error { return nil }
func (clock) Replay(on occurrence.Routine, to time.Time) (iter.Seq[occurrence.Occurrence], bool) {
	return on.Past(to), true
}

// on is a hook's trigger: its watcher's events of a type, and its folder.
type on struct{ h hooks.Hook }

func (t *on) Name() string                 { return t.h.Name }
func (t *on) Path() string                 { return t.h.Path }
func (t *on) Description() string          { return t.h.Description }
func (t *on) Source() string               { return t.h.Source }
func (t *on) Settings() []settings.Setting { return t.h.Settings() }
func (t *on) Store() *Store                { return hookStore }
func (t *on) watcher() string              { return t.h.On.Watcher }

// config: no schedule, its staleness (how old an event may be) and rate.
func (t *on) config(a *App, c *HookConfig) error {
	c.Batch, c.On = t.h.Batch, t.h.On
	vals, err := (settings.Store{Path: a.Layout.Config(), Extra: t.h.Settings()}).Values()
	if err != nil {
		return err
	}
	c.Schedule, c.Rate = "", vals.Int(t.h.Key("rate"))
	c.Staleness, err = vals.Duration(t.h.Key("staleness"))
	return err
}

func (t *on) Replay(occurrence.Routine, time.Time) (iter.Seq[occurrence.Occurrence], bool) {
	return nil, false
}

func (t *on) approval() *trust.Trigger {
	return &trust.Trigger{Watcher: t.h.On.Watcher, Type: t.h.On.Type, Batch: t.h.Batch}
}

func (t *on) problems(a *App, failing bool) []Problem { return a.listening(t.h, failing) }

// needs: its watcher's.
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

// Hooks are every hook, sorted by name, and those that don't load. A name
// a routine or a watcher has too is broken for the hook.
func (a *App) Hooks() ([]*Hook, []Broken, error) {
	items, broken, err := a.group(GroupHooks)
	return as[*Hook](items), broken, err
}

// hookOf is h as a Hook; set is the routines folder (its partials).
func hookOf(h hooks.Hook, set *routines.Set) *Hook {
	t := &on{h: h}
	x := &Hook{trigger: t, file: t}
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
func (a *App) FindHook(name string) (*Hook, error) { return findAs[*Hook](a, GroupHooks, name) }

// HooksOn are the hooks that listen to each watcher, by its name.
func (a *App) HooksOn() map[string][]hooks.Hook {
	all, _, _ := a.Hooks()
	out := map[string][]hooks.Hook{}
	for _, x := range all {
		h := x.trigger.(*on).h
		out[h.On.Watcher] = append(out[h.On.Watcher], h)
	}
	return out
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
// hooks among on (those listening to it) that act on it.
func WatcherEvents(w watchers.Watcher, on []hooks.Hook) []WatcherEvent {
	out := make([]WatcherEvent, 0, len(w.Events))
	for _, e := range w.Events {
		ev := WatcherEvent{Type: e.Type, Label: e.Label, Hooks: []string{}}
		for _, h := range on {
			if h.On.Matches(e.Type) {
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

// listening is what keeps a hook from hearing its watcher's events: no such
// watcher, one that doesn't load or doesn't print its type, isn't trusted or
// is paused, and (failing) one whose polls fail or whose stream keeps ending.
func (a *App) listening(h hooks.Hook, failing bool) []Problem {
	w := h.On.Watcher
	found, err := a.FindWatcher(w)
	var broken Broken
	switch {
	case err == nil:
	case !watcherStore.Exists(a.Layout, w):
		return []Problem{{Text: "it listens to " + w + ", which isn't a watcher",
			Fix: product.Command + " watchers add " + w + " --from <folder>/" + watchers.DescriptionFile}}
	case errors.As(err, &broken):
		return []Problem{{Text: fmt.Sprintf("its watcher %s doesn't load: %v", w, broken.Err)}}
	default:
		return []Problem{{Text: err.Error()}}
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
	if on, err := a.Enabled(WatcherItem(found)); err == nil && !on {
		return []Problem{{Text: "its watcher " + w + " is paused", Watcher: w, Fix: product.Command + " watchers resume " + w}}
	}
	if ws := a.WatcherStates()[w]; failing && ws != nil && ws.Error != "" {
		return []Problem{{Text: "its watcher " + w + " is failing: " + ws.Error, Watcher: w}}
	}
	return nil
}

// Fire runs a hook for an event given by hand (a sample: `hooks fire`), as a
// watcher's would, but now and whatever its staleness and rate.
func (a *App) Fire(ctx context.Context, x *Hook, ev watchers.Event, o RunOptions) (*RunResult, error) {
	ev, err := a.fired(x, ev)
	if err != nil {
		return nil, err
	}
	o.Occurrence = hooks.Occurrence(occurrence.Manual, ev)
	return a.Run(ctx, x, o)
}

// CheckFire is why x can't be fired with ev now, before it's started.
func (a *App) CheckFire(x *Hook, ev watchers.Event, dryRun bool) error {
	if _, err := a.fired(x, ev); err != nil {
		return err
	}
	return a.CheckRun(x, dryRun)
}

func (a *App) fired(x *Hook, ev watchers.Event) (watchers.Event, error) {
	if x.Watcher() == "" {
		return ev, fmt.Errorf("%s isn't a hook", x.Name())
	}
	if ev.Watcher == "" {
		ev.Watcher = x.Watcher()
	}
	// As the watcher's would be: one of a type it doesn't print is dropped.
	if w, err := a.FindWatcher(ev.Watcher); err == nil && !w.Declares(ev.Type) {
		return ev, fmt.Errorf("the watcher %s doesn't print %s events: it declares %s", w.Name, ev.Type, declaredText(w))
	}
	return ev, nil
}

// WriteBuiltins are the built-in tools among names that can change
// something, on the configured backend (any it doesn't know may).
func (a *App) WriteBuiltins(names []string) []string {
	var set *llm.BuiltinSet
	if b, err := a.Backend(); err == nil {
		set = b.Info().Builtins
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
