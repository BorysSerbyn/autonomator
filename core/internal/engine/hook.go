package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

type action interface {
	Kind() Kind
	approval(a *App) (trust.Approval, error)
	needs(a *App) []need
	secrets() []programs.Secret
	config(a *App, vals settings.Values, data string, c *RunConfig) error
	problems(a *App) []problem.Problem
	check(ctx context.Context, a *App, rd *Readiness)
	reaches(a *App) []string
	run(ctx context.Context, a *App, rc runContext) (*RunResult, error)
	prompt() (*routines.Routine, *routines.Set)
	program() *programs.Program
	undeclaredOutcome() bool
	signIns() []SignInNeed
}

type file interface {
	Name() string
	Path() string
	Description() string
	Source() string
	Settings() []settings.Setting
	Store() *Store
}

type Hook struct {
	file
	trigger trigger
	action  action
}

func routineOf(x interface {
	file
	action
}) *Hook {
	return &Hook{file: x, trigger: onSchedule{}, action: x}
}

func hookOf(h hooks.Hook, set *routines.Set) *Hook {
	t := &onEvents{h: h}
	x := &Hook{file: t, trigger: t}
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

func init() {
	hookStore.load = folderLoad(hookStore, hooks.In, func(l Layout) func(hooks.Hook) Item {
		partials, err := routines.Load(l.Routines())
		if err != nil {
			partials = nil
		}
		return func(h hooks.Hook) Item { return hookOf(h, partials) }
	})
	hookStore.add = func(a *App, name, from string, replace bool) (string, error) {
		h, err := a.AddHook(name, from, replace)
		return h.Path, err
	}
}

func (h *Hook) Kind() Kind { return h.action.Kind() }

func (h *Hook) IsHook() bool { return hookGroup(h.Store().Group) }

func (h *Hook) secrets() []programs.Secret { return h.action.secrets() }

func (h *Hook) Prompt() *routines.Routine { r, _ := h.action.prompt(); return r }

func (h *Hook) Program() *programs.Program { return h.action.program() }

func (h *Hook) subject() subject { return subjectOf(h.Store(), h.Name(), h.Kind()) }

func (h *Hook) key(field string) string { return h.Store().Key(h.Name(), field) }

func (h *Hook) problems(a *App) []problem.Problem {
	return append(h.action.problems(a), h.trigger.problems(a, true)...)
}

func (h *Hook) needs(a *App) []need { return append(h.action.needs(a), h.trigger.needs(a)...) }

func (h *Hook) approval(a *App) (trust.Approval, error) {
	ap, err := h.action.approval(a)
	ap.Trigger = h.trigger.approval()
	return ap, err
}

func (h *Hook) signIns() []SignInNeed {
	return append(append([]SignInNeed{{h.Name(), h.Store().Noun}}, h.action.signIns()...), h.trigger.signIns()...)
}

func (h *Hook) WriteWarning(writes []string) string { return h.trigger.writeWarning(writes) }

type TurnOn struct {
	Resumes   bool
	Ask, Done string
}

func (a *App) TurnOn(x *Hook, c RunConfig) TurnOn {
	t, _ := x.trigger.turnOn(a, x, c)
	return TurnOn{Resumes: t.resumes, Ask: t.ask, Done: t.done}
}

func (h *Hook) run(ctx context.Context, a *App, rc runContext) (*RunResult, error) {
	evs, err := h.trigger.events(rc.occ)
	if err != nil {
		return &RunResult{Kind: h.Kind()}, err
	}
	rc.events, rc.subject = evs, h.subject()
	return h.action.run(ctx, a, rc)
}

type runContext struct {
	occ     occurrence.Actual
	started time.Time
	dryRun  bool
	log     io.Writer
	cfg     RunConfig
	events  []occurrence.Observed
	subject subject
	id      string
	note    func(func(*runstatus.Run))
}

type RunResult struct {
	Kind    Kind
	Inputs  map[string]any
	Agent   *llm.Result
	Program *programs.Execution
	Note    string
	Line    string
}

var runGroups = []string{GroupRoutines, GroupHooks}

func (a *App) All(kinds ...Kind) ([]*Hook, []Broken, error) {
	items, broken, err := a.group(GroupRoutines)
	all := as[*Hook](items)
	if len(kinds) == 0 || err != nil {
		return all, broken, err
	}
	return slices.DeleteFunc(all, func(x *Hook) bool { return !slices.Contains(kinds, x.Kind()) }),
		slices.DeleteFunc(broken, func(b Broken) bool { return !slices.Contains(kinds, b.Kind) }), nil
}

func (a *App) Find(name string) (*Hook, error) { return a.FindIn(GroupRoutines, name) }

func (a *App) FindHook(name string) (*Hook, error) { return a.FindIn(GroupHooks, name) }

func (a *App) FindIn(group, name string) (*Hook, error) { return findAs[*Hook](a, group, name) }

func (a *App) Hooks() ([]*Hook, []Broken, error) {
	items, broken, err := a.group(GroupHooks)
	return as[*Hook](items), broken, err
}

func (a *App) FindAny(name string) (*Hook, error) {
	g := GroupRoutines
	if hookStore.Exists(a.Layout, name) {
		g = GroupHooks
	}
	return a.FindIn(g, name)
}

func (a *App) runnables() ([]*Hook, error) {
	var out []*Hook
	for _, g := range runGroups {
		items, _, err := a.group(g)
		if err != nil {
			return nil, err
		}
		out = append(out, as[*Hook](items)...)
	}
	return out, nil
}

func (a *App) HooksOn() map[string][]hooks.Hook {
	all, _, _ := a.Hooks()
	out := map[string][]hooks.Hook{}
	for _, x := range all {
		if t := x.trigger.approval(); t != nil {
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

func (a *App) listening(h hooks.Hook, failing bool) []problem.Problem {
	w := h.On.Watcher
	found, err := a.FindWatcher(w)
	var broken Broken
	switch {
	case err == nil:
	case !watcherStore.Exists(a.Layout, w):
		return []problem.Problem{{Text: "it listens to " + w + ", which isn't a watcher",
			Fix: product.Command + " watchers add " + w + " --from <folder>/" + watchers.DescriptionFile}}
	case errors.As(err, &broken):
		return []problem.Problem{{Text: fmt.Sprintf("its watcher %s doesn't load: %v", w, broken.Err)}}
	default:
		return []problem.Problem{{Text: err.Error()}}
	}
	if err := a.CheckOn(h.On); err != nil {
		return []problem.Problem{{Text: fmt.Sprintf("it listens for %s, which its watcher %s doesn't print (it declares %s)", h.On.Type, w, declaredText(found)),
			Fix: "edit on.type in its file to one of them and `" + product.Command + " hooks update " + h.Name + " --from <file>`"}}
	}
	why, err := a.WatcherUntrusted(found)
	switch {
	case err != nil:
		return []problem.Problem{{Text: err.Error()}}
	case why != "":
		return []problem.Problem{{Text: "its watcher " + w + " isn't trusted (" + why + ")", Watcher: w, Trust: true,
			Fix: product.Command + " hooks trust " + h.Name + " (it trusts its watcher too)"}}
	}
	if on, err := a.Enabled(WatcherItem(found)); err == nil && !on {
		return []problem.Problem{{Text: "its watcher " + w + " is paused", Watcher: w, Fix: product.Command + " watchers resume " + w}}
	}
	if ws := a.WatcherStates()[w]; failing && ws != nil && ws.Error != "" {
		return []problem.Problem{{Text: "its watcher " + w + " is failing: " + ws.Error, Watcher: w}}
	}
	return nil
}

func (a *App) Fire(ctx context.Context, x *Hook, ev occurrence.Observed, o RunOptions) (*RunResult, error) {
	ev, err := x.trigger.fire(a, x.Name(), ev)
	if err != nil {
		return nil, err
	}
	o.Occurrence = occurrence.Of(x.Name(), occurrence.Manual, ev)
	return a.Run(ctx, x, o)
}

func (a *App) CheckFire(x *Hook, ev occurrence.Observed, dryRun bool) error {
	if _, err := x.trigger.fire(a, x.Name(), ev); err != nil {
		return err
	}
	return a.CheckRun(x, dryRun)
}

func (a *App) AddHook(name, from string, replace bool) (hooks.Hook, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return hooks.Hook{}, err
	}
	parsed, err := hooks.Parse(name, from, string(raw))
	if err != nil {
		return hooks.Hook{}, err
	}
	if p := a.NoModel(); p != nil && parsed.Prompt != nil {
		return hooks.Hook{}, p.Err()
	}
	if err := a.CheckOn(parsed.On); err != nil {
		return hooks.Hook{}, err
	}
	if parsed.Program != nil {
		if err := a.secretNameFree(name, hookStore.Noun, parsed.Program.Secrets); err != nil {
			return hooks.Hook{}, err
		}
	}
	return add(a, hookStore, hooks.In(a.Layout.Hooks()), name, from, replace, parsed.Settings())
}

func declaredText(w watchers.Watcher) string {
	parts := make([]string, len(w.Events))
	for i, e := range w.Events {
		parts[i] = e.Type + " (" + e.Label + ")"
	}
	return strings.Join(parts, ", ")
}
