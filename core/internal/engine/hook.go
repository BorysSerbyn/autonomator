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

func (a *App) Hooks() ([]*Hook, []Broken, error) {
	items, broken, err := a.group(GroupHooks)
	return as[*Hook](items), broken, err
}

func (a *App) FindHook(name string) (*Hook, error) { return findAs[*Hook](a, GroupHooks, name) }

func (a *App) HooksOn() map[string][]hooks.Hook {
	all, _, _ := a.Hooks()
	out := map[string][]hooks.Hook{}
	for _, x := range all {
		if t := x.spec(); t != nil {
			out[t.Watcher] = append(out[t.Watcher], hooks.Hook{Name: x.Name(), On: hooks.On{Watcher: t.Watcher, Type: t.Type}, Batch: t.Batch})
		}
	}
	return out
}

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

func (a *App) CheckOn(on hooks.On) error {
	w, err := a.FindWatcher(on.Watcher)
	if err != nil || on.Type == "" || w.Declares(on.Type) {
		return nil
	}
	return fmt.Errorf("on.type %s isn't one of the events the watcher %s prints: it declares %s", on.Type, on.Watcher, declaredText(w))
}

func declaredText(w watchers.Watcher) string {
	parts := make([]string, len(w.Events))
	for i, e := range w.Events {
		parts[i] = e.Type + " (" + e.Label + ")"
	}
	return strings.Join(parts, ", ")
}

type WatcherEvent struct {
	Type  string   `json:"type"`
	Label string   `json:"label" desc:"Label is what it means, in words (\"End key pressed\")."`
	Hooks []string `json:"hooks" desc:"Hooks are the hooks that act on it: those listening for its type, and\nthose listening for every type."`
}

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

func WatcherHint(w watchers.Watcher) string {
	if w.Declared() {
		return ""
	}
	return "it doesn't declare the events it prints: list them under events in its " + watchers.DescriptionFile +
		" (like key.end: End key pressed), so hooks pick from them and say what each means"
}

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

func (a *App) Fire(ctx context.Context, x *Hook, ev watchers.Event, o RunOptions) (*RunResult, error) {
	ev, err := x.fire(a, x.Name(), ev)
	if err != nil {
		return nil, err
	}
	o.Occurrence = hooks.Occurrence(occurrence.Manual, ev)
	return a.Run(ctx, x, o)
}

func (a *App) CheckFire(x *Hook, ev watchers.Event, dryRun bool) error {
	if _, err := x.fire(a, x.Name(), ev); err != nil {
		return err
	}
	return a.CheckRun(x, dryRun)
}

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
