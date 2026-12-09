package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

// Hooks are every hook, sorted by name, and those that don't load. A name
// a routine or a watcher has too is broken for the hook.
func (a *App) Hooks() ([]*Hook, []Broken, error) {
	items, broken, err := a.group(GroupHooks)
	return as[*Hook](items), broken, err
}

// FindHook is the hook named name.
func (a *App) FindHook(name string) (*Hook, error) { return findAs[*Hook](a, GroupHooks, name) }

// HooksOn are the hooks that listen to each watcher, by its name.
func (a *App) HooksOn() map[string][]hooks.Hook {
	all, _, _ := a.Hooks()
	out := map[string][]hooks.Hook{}
	for _, x := range all {
		if on := x.Trigger.Listens(); on != nil {
			out[on.Watcher] = append(out[on.Watcher], hooks.Hook{Name: x.Name(), On: *on, Batch: x.Trigger.Batches()})
		}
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
	return x.Trigger.fire(a, x.Name(), ev)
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
