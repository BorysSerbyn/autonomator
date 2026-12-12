package engine

import (
	"errors"
	"fmt"
	"iter"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type stream struct{ w streams.Stream }

func (w *stream) Name() string                   { return w.w.Name }
func (w *stream) Path() string                   { return w.w.Path }
func (w *stream) Description() string            { return w.w.Description }
func (w *stream) Source() string                 { return w.w.Source }
func (w *stream) Settings() []settings.Setting   { return w.w.Program.Settings() }
func (w *stream) Store() *Store                  { return streamStore }
func (w *stream) secrets() []programs.Secret     { return w.w.Program.Secrets }
func (w *stream) Dependencies(*App) []Dependency { return programDependencies(w.w.Program) }

func (w *stream) approval(*App) (trust.Approval, error) {
	sum, err := programs.Checksum(w.w.Program.Executable)
	if err != nil {
		return trust.Approval{}, fmt.Errorf("its executable can't be read: %w", err)
	}
	tp := &trust.Program{Executable: sum, Description: programs.ChecksumText(w.w.Source)}
	for _, s := range w.w.Program.Secrets {
		tp.Secrets = append(tp.Secrets, s.Name)
	}
	for _, e := range w.w.Events {
		if tp.Events == nil {
			tp.Events = map[string]string{}
		}
		tp.Events[e.Type] = e.Label
	}
	return trust.Approval{Stream: tp, Permissions: w.w.Program.Permissions}, nil
}

func init() {
	streamStore.load = folderLoad(streamStore, streams.In, func(Layout) func(streams.Stream) Installation {
		return func(w streams.Stream) Installation { return &stream{w: w} }
	})
	streamStore.add = func(a *App, name, from string, replace bool) (string, error) {
		w, err := a.AddStream(name, from, replace)
		return w.Path, err
	}
}

func StreamInstallation(w streams.Stream) Installation { return &stream{w: w} }

type eventStream interface {
	replay(l occurrence.Listening, hook string, to time.Time) (iter.Seq[occurrence.Expected], bool)
	problems(a *App, failing bool) []problem.Problem
	dependencies(a *App, hook string) []Dependency
	paused(a *App) string
}

type theClock struct{}

func (theClock) replay(l occurrence.Listening, hook string, to time.Time) (iter.Seq[occurrence.Expected], bool) {
	return l.Replay(hook, to), true
}

func (theClock) problems(*App, bool) []problem.Problem  { return nil }
func (theClock) dependencies(*App, string) []Dependency { return nil }
func (theClock) paused(*App) string                     { return "" }

type namedStream string

func (namedStream) replay(occurrence.Listening, string, time.Time) (iter.Seq[occurrence.Expected], bool) {
	return nil, false
}

func (w namedStream) dependencies(a *App, hook string) []Dependency {
	deps := []Dependency{Stream{string(w), hook}, SignIn{string(w), programs.KindStream}}
	if found, err := a.FindStream(string(w)); err == nil {
		deps = append(deps, programDependencies(found.Program)...)
	}
	return through(DependentView{programs.KindStream, string(w)}, deps)
}

func (w namedStream) paused(a *App) string {
	if found, err := a.FindStream(string(w)); err == nil {
		if on, err := a.Enabled(StreamInstallation(found)); err == nil && !on {
			return "its stream " + string(w) + " is paused"
		}
	}
	return ""
}

type Stream struct{ name, hook string }

func (w Stream) Name() string { return "the " + w.name + " stream" }

func (w Stream) Unmet(a *App) *problem.Problem {
	found, err := a.FindStream(w.name)
	var broken Broken
	switch {
	case err == nil:
	case !streamStore.Exists(a.Layout, w.name):
		return &problem.Problem{Text: "isn't installed", Fix: product.Command + " streams add " + w.name + " --from <folder>/" + streams.DescriptionFile}
	case errors.As(err, &broken):
		return &problem.Problem{Text: fmt.Sprintf("doesn't load: %v", broken.Err)}
	default:
		return &problem.Problem{Text: err.Error()}
	}
	switch why, err := a.StreamUntrusted(found); {
	case err != nil:
		return &problem.Problem{Text: err.Error()}
	case why != "":
		return &problem.Problem{Text: "isn't trusted (" + why + ")", Trust: true,
			Fix: product.Command + " hooks trust " + w.hook + " (it trusts its stream too)"}
	}
	if why := namedStream(w.name).paused(a); why != "" {
		return &problem.Problem{Text: "is paused", Fix: product.Command + " streams resume " + w.name}
	}
	return nil
}

func (w namedStream) problems(a *App, failing bool) []problem.Problem {
	name := string(w)
	found, err := a.FindStream(name)
	if err != nil {
		return nil
	}
	if ps := a.appProblems("its stream "+name, found.Program.Needs); len(ps) > 0 {
		for i := range ps {
			ps[i].Stream = name
		}
		return ps
	}
	if a.streamHeld(found) != "" {
		return nil
	}
	for _, app := range found.Program.Needs {
		if !a.ExternalAppRunning(app) {
			return []problem.Problem{{Text: "its stream " + name + " needs " + app + " running", Stream: name, Fix: product.Command + " apps open " + app}}
		}
	}
	if ws := a.StreamStates()[name]; failing && ws != nil && ws.Error != "" {
		return []problem.Problem{{Text: "its stream " + name + " is failing: " + ws.Error, Stream: name}}
	}
	return nil
}

func (a *App) streamHeld(w streams.Stream) string {
	for _, app := range w.Program.Needs {
		if by := a.heldBy(app); len(by) > 0 {
			return heldText(app, by)
		}
	}
	return ""
}

func (a *App) AddStream(name, from string, replace bool) (streams.Stream, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return streams.Stream{}, err
	}
	parsed, err := streams.Parse(name, string(raw))
	if err != nil {
		return streams.Stream{}, err
	}
	if err := a.secretNameFree(name, streamStore.Noun, parsed.Program.Secrets); err != nil {
		return streams.Stream{}, err
	}
	return add(a, streamStore, streams.In(a.Layout.Streams()), name, from, replace, nil)
}

type StreamEvent struct {
	Type  string   `json:"type"`
	Label string   `json:"label" desc:"Label is what it means, in words (\"End key pressed\")."`
	Hooks []string `json:"hooks" desc:"Hooks are the hooks that act on it: those listening for its type, and\nthose listening for every type."`
}

func StreamEvents(w streams.Stream, on []hooks.Hook) []StreamEvent {
	out := make([]StreamEvent, 0, len(w.Events))
	for _, e := range w.Events {
		ev := StreamEvent{Type: e.Type, Label: e.Label, Hooks: []string{}}
		for _, h := range on {
			if h.On.Matches(e.Type) {
				ev.Hooks = append(ev.Hooks, h.Name)
			}
		}
		out = append(out, ev)
	}
	return out
}

func StreamHint(w streams.Stream) string {
	if w.Declared() {
		return ""
	}
	return "it doesn't declare the events it prints: list them under events in its " + streams.DescriptionFile +
		" (like key.end: End key pressed), so hooks pick from them and say what each means"
}

func (a *App) Streams() ([]streams.Stream, []Broken, error) {
	installations, broken, err := a.group(GroupStreams)
	var out []streams.Stream
	for _, x := range as[*stream](installations) {
		out = append(out, x.w)
	}
	return out, broken, err
}

func (a *App) FindStream(name string) (streams.Stream, error) {
	x, err := findAs[*stream](a, GroupStreams, name)
	if err != nil {
		return streams.Stream{}, err
	}
	return x.w, nil
}

func (a *App) StreamUntrusted(w streams.Stream) (string, error) {
	why, _, err := a.untrusted(StreamInstallation(w), "changed since you trusted it: %s")
	return why, err
}

type StreamReview struct {
	Stream    *streams.Stream
	Trusted   bool
	Untrusted string
	Changes   []string
	Approval  *trust.Approval
}

func (a *App) HookStreamReview(name string) StreamReview {
	var r StreamReview
	w, err := a.FindStream(name)
	if err != nil {
		r.Untrusted = err.Error()
		return r
	}
	r.Stream = &w
	rv, err := a.Review(StreamInstallation(w))
	switch {
	case err != nil:
		r.Untrusted = err.Error()
	case !rv.Known:
		r.Untrusted, r.Approval = "not trusted yet", &rv.Approval
	case !rv.Trusted:
		r.Untrusted, r.Changes, r.Approval = "changed since it was trusted", rv.Changes, &rv.Approval
	default:
		r.Changes, r.Trusted = rv.Changes, true
	}
	return r
}

func (a *App) TrustWith(name string, approval *trust.Approval, stream *StreamReview) error {
	approve := map[string]trust.Approval{}
	if approval != nil {
		approve[name] = *approval
	}
	if stream != nil && stream.Approval != nil {
		approve[stream.Stream.Name] = *stream.Approval
	}
	if len(approve) == 0 {
		return nil
	}
	return a.trustStore().Trust(approve, time.Now())
}

func (a *App) StreamStates() map[string]*streams.StreamState {
	st, err := streams.LoadState(a.Layout.StreamState())
	if err != nil {
		return nil
	}
	return st.Streams
}

func (a *App) streamInvocation(w streams.Stream) (programs.Invocation, error) {
	rec, ok, err := a.trustedRecord(w.Name)
	if err != nil {
		return programs.Invocation{}, err
	}
	sum, err := programs.Checksum(w.Program.Executable)
	if err != nil {
		return programs.Invocation{}, fmt.Errorf("its executable can't be read: %w", err)
	}
	if !ok || rec.Stream == nil || rec.Stream.Executable != sum {
		return programs.Invocation{}, fmt.Errorf("its executable isn't the one you trusted: review it with `%s streams trust %s`", product.Command, w.Name)
	}
	vars := map[string]string{}
	if err := a.secretEnv(w.Program.Kind, w.Name, w.Program.Secrets, vars); err != nil {
		return programs.Invocation{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return programs.Invocation{}, err
	}
	dir := a.Layout.StreamData(w.Name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return programs.Invocation{}, err
	}
	return programs.Invocation{Executable: w.Program.Executable, Args: w.Program.Args, Dir: dir, Env: programs.Environment(home, vars)}, nil
}
