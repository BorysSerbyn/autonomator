package engine

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"os"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/userfiles"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type stream struct{ parsed streams.Stream }

func (x *stream) Name() string        { return x.parsed.Name }
func (x *stream) Path() string        { return x.parsed.Path }
func (x *stream) Description() string { return x.parsed.Description }
func (x *stream) Source() string      { return x.parsed.Source }
func (x *stream) Settings() []settings.Setting {
	return settings.StreamSettings(settingKey(Streams.Name(), x.parsed.Name, ""))
}
func (x *stream) Store() Store                   { return Streams }
func (x *stream) Section() string                { return Streams.Name() }
func (x *stream) secretPrefix() string           { return Streams.Noun() }
func (x *stream) secrets() []programs.Secret     { return x.parsed.Program.Secrets }
func (x *stream) Dependencies(*App) Dependencies { return programDependencies(x.parsed.Program) }
func (x *stream) turnOn(*App) (TurnOn, error)    { return TurnOn{}, nil }

func (x *stream) approval(*App) (trust.Approval, error) {
	sum, err := programs.Checksum(x.parsed.Program.Executable)
	if err != nil {
		return trust.Approval{}, fmt.Errorf("its executable can't be read: %w", err)
	}
	tp := &trust.Stream{Program: trust.Program{Executable: sum, Description: programs.ChecksumText(x.parsed.Source)}}
	for _, s := range x.parsed.Program.Secrets {
		tp.Secrets = append(tp.Secrets, s.Name)
	}
	for _, e := range x.parsed.Events {
		if tp.Events == nil {
			tp.Events = map[string]string{}
		}
		tp.Events[e.Type] = e.Label
	}
	return trust.Approval{Stream: tp}, nil
}

type streamStore struct{ place }

func (s *streamStore) holder(g *graph, name string) owner {
	d := Stream{name}
	return g.hold(d.called()+":"+name, func() Node { return d.object() }).(owner)
}

func (s *streamStore) load(l Layout) ([]Installation, []Broken, error) {
	set, err := read.Streams(l.Streams())
	return folderLoad(set, err, func(parsed streams.Stream) Installation { return &stream{parsed: parsed} })
}

func (s *streamStore) add(a *App, w userfiles.Writers, name, from string, replace bool) (string, error) {
	added, err := a.AddStream(w, name, from, replace)
	return added.Path, err
}

func (s *streamStore) writer(w userfiles.Writers) userfiles.Writer { return w.Streams }

func (s *streamStore) Read(t *templates.Template, path, text string) error {
	parsed, err := read.Stream(t.Name, text)
	if err != nil {
		return err
	}
	t.Describe(parsed.Description)
	t.Events = []string{}
	for _, e := range parsed.Events {
		t.Events = append(t.Events, e.Type)
	}
	t.Executables = []string{programs.ExecutableBeside(path, text)}
	t.Brings(Apps.Noun(), templates.AppNames(parsed.Program)...)
	return nil
}

func StreamInstallation(parsed streams.Stream) Installation { return &stream{parsed: parsed} }

type eventStream interface {
	replay(l occurrence.Listening, hook string, to time.Time) (iter.Seq[occurrence.Expected], bool)
	paused(a *App) string
}

type theClock struct{}

func (theClock) replay(l occurrence.Listening, hook string, to time.Time) (iter.Seq[occurrence.Expected], bool) {
	return l.Replay(hook, to), true
}

func (theClock) paused(*App) string { return "" }

type Stream struct{ name string }

func (s Stream) Name() string             { return s.name }
func (s Stream) Target() runstatus.Target { return runstatus.Target{Stream: s.name}.Aimed("") }
func (s Stream) Named() said.Text         { return said.T("its stream " + s.name) }

func (s Stream) untrusted(a *App) said.Text {
	why, _ := a.graph.object(s).(owner).own().trustState()
	return why
}

func (Stream) called() string { return "stream" }

func (Stream) replay(occurrence.Listening, string, time.Time) (iter.Seq[occurrence.Expected], bool) {
	return nil, false
}

func (s Stream) paused(a *App) string {
	if found, err := a.FindStream(s.name); err == nil {
		if on, err := a.Enabled(StreamInstallation(found)); err == nil && !on {
			return "paused"
		}
	}
	return ""
}

func (s Stream) Dependencies(a *App) Dependencies {
	if found, err := a.FindStream(s.name); err == nil {
		return programDependencies(found.Program)
	}
	return nil
}

func (s Stream) view(a *App, users dependents) StreamFacts {
	v := StreamFacts{Name: s.name, Dependents: users.on(s)}
	x, p := a.loaded(Streams, s.name)
	if p != nil {
		v.Problem, v.Fix = said.T("it ", p.What), p.Fix
		v.stand()
		return v
	}
	found := x.(*stream).parsed
	v.Path, v.Description, v.Mode, v.Program = found.Path, found.Description, found.Mode, programView(a, Streams.Noun(), found.Program)
	nodes := x.Dependencies(a).needs(a)
	untrusted := a.graph.untrustedIn(a, nodes)
	v.Dependencies, v.Undeclared = a.dependencyRows(nodes, untrusted...), StreamUndeclared(found)
	v.Held = heldIn(v.Dependencies)
	if found.Mode == streams.ModePoll {
		v.Interval, v.Timeout = settings.DurationText(found.Interval), settings.DurationText(found.Timeout)
	}
	v.Enabled, _ = a.Enabled(x)
	rv, err := a.Review(x)
	v.Changes = rv.Changes
	switch why, p := rv.state(TrustCommand(x), err); {
	case !why.IsZero():
		v.Untrusted = why
	case p != nil:
		v.Problem, v.Fix = said.T("it ", p.What), p.Fix
	case len(untrusted) > 0:
		v.Untrusted = untrusted[0].What
	default:
		v.Trusted = true
	}
	if st := a.StreamStates()[s.name]; st != nil {
		v.LastPollAt, v.StartedAt, v.LastEventAt = st.LastPollAt, st.StartedAt, st.LastEventAt
		if v.Held == "" {
			v.Error, v.ErrorAt = st.Failing(), st.ErrorAt
		}
	}
	if found.Declared() {
		v.Events = a.streamEvents(found)
	}
	v.stand()
	v.Actions.toggle(Streams.Name(), s.name, !v.Trusted, v.Enabled, v.Trusted)
	if v.Program != nil && len(v.Program.Secrets) > 0 {
		v.Actions.add("sign-in", "", s.name)
	}
	if !v.Error.IsZero() {
		v.Actions.add("dismiss", Streams.Name(), s.name)
	}
	v.Actions.add("edit", Streams.Name(), s.name)
	v.Actions.add("delete", Streams.Name(), s.name)
	return v
}

func (s Stream) describe(a *App, r *DependencyFacts) {
	v := s.view(a, dependents{})
	v.Dependencies = nil
	r.Stream = &v
}

func (Stream) outcome() runstatus.Outcome { return "" }

func heldIn(rows []DependencyFacts) string {
	for _, r := range rows {
		if r.App != nil && !r.Off && len(r.App.HeldBy) > 0 {
			return heldText(r.Name, r.App.HeldBy)
		}
	}
	return ""
}

type streamsAsked struct{ Names []string }

func (a *App) StreamViews(names []string) ([]StreamFacts, error) {
	return answered[[]StreamFacts](a, &streamsAsked{names})
}

func (a *App) StreamView(name string) (StreamFacts, error) {
	return first(a.StreamViews([]string{name}))
}

func (q *streamsAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.current()
	users := a.dependents()
	out := make([]StreamFacts, len(q.Names))
	for i, name := range q.Names {
		out[i] = Stream{name}.view(a, users)
	}
	return out, users.err
}

type streamObject struct {
	def   Stream
	state atomic.Pointer[streamState]
	edges
	installationState
}

type streamState struct {
	unusable       *problem.Problem
	paused, onHold bool
	waitsForApp    string
	failing        said.Text
}

func (s Stream) object() object { return &streamObject{def: s} }

func (o *streamObject) Name() string             { return o.def.name }
func (o *streamObject) Target() runstatus.Target { return o.def.Target() }
func (o *streamObject) Key() string              { return objectKey(o.def) }
func (o *streamObject) definition() Dependency   { return o.def }

func (o *streamObject) held() bool { s := o.state.Load(); return s != nil && s.paused }

func (o *streamObject) gather(_ context.Context, a *App) error {
	s := o.def
	st := streamState{paused: s.paused(a) != ""}
	x, unusable := a.loaded(Streams, s.name)
	if st.unusable = unusable; x != nil {
		o.approve(a, x)
	}
	if found, err := a.FindStream(s.name); err == nil {
		rows := a.dependencyRows(StreamInstallation(found).Dependencies(a).needs(a))
		st.onHold = heldIn(rows) != ""
		for _, r := range rows {
			if r.App != nil && !r.Off && !r.App.Running && r.App.Problem.IsZero() && st.waitsForApp == "" {
				st.waitsForApp = r.Name
			}
		}
	}
	if state := a.StreamStates()[s.name]; state != nil {
		st.failing = state.Failing()
	}
	o.state.Store(&st)
	return nil
}

func (o *streamObject) Problems() []problem.Problem {
	s, name := o.state.Load(), o.def.name
	if s == nil {
		return nil
	}
	var out []problem.Problem
	p := s.unusable
	if p == nil {
		_, p = o.trustState()
	}
	if p == nil && s.paused {
		p = &problem.Problem{What: said.T("is paused"), Fix: said.T(said.Cmd("streams", "resume", name)), Severity: problem.Error}
	}
	if p != nil {
		blocked := *p
		blocked.What, blocked.Blocks = said.T("the stream "+name+" ", p.What), true
		out = append(out, blocked)
	}
	switch {
	case s.onHold:
	case s.waitsForApp != "":
		out = append(out, problem.Problem{What: said.T("the stream " + name + " needs " + s.waitsForApp + " running"), Fix: said.T(said.Cmd("apps", "open", s.waitsForApp)), Severity: problem.Error})
	case !s.failing.IsZero():
		out = append(out, problem.Problem{What: said.T("the stream "+name+" is failing: ", s.failing), Severity: problem.Error})
	}
	return out
}

func (a *App) streamHeld(parsed streams.Stream) string {
	return heldIn(a.dependencyRows(StreamInstallation(parsed).Dependencies(a).needs(a)))
}

func (a *App) AddStream(w userfiles.Writers, name, from string, replace bool) (streams.Stream, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return streams.Stream{}, err
	}
	parsed, err := read.Stream(name, string(raw))
	if err != nil {
		return streams.Stream{}, err
	}
	if err := a.secretNameFree(Streams, name, parsed.Program.Secrets); err != nil {
		return streams.Stream{}, err
	}
	parsed.Path, err = addFolder(a, w.Streams, Streams, name, from, replace)
	return parsed, err
}

func (a *App) streamEvents(parsed streams.Stream) []StreamEventFacts {
	out := make([]StreamEventFacts, 0, len(parsed.Events))
	for _, e := range parsed.Events {
		hooks := []string{}
		for _, n := range installed[hooked](a.graph) {
			if n.ownHook().hears(parsed.Name, e.Type) {
				hooks = append(hooks, n.Name())
			}
		}
		out = append(out, StreamEventFacts{Type: e.Type, Label: e.Label, Hooks: hooks})
	}
	return out
}

func StreamUndeclared(parsed streams.Stream) bool { return !parsed.Declared() }

func (a *App) Streams() ([]streams.Stream, []Broken, error) {
	installations, broken, err := a.installed(Streams)
	var out []streams.Stream
	for _, x := range installations {
		out = append(out, x.(*stream).parsed)
	}
	return out, broken, err
}

func (a *App) FindStream(name string) (streams.Stream, error) {
	x, err := a.find(Streams, name)
	if err != nil {
		return streams.Stream{}, err
	}
	return x.(*stream).parsed, nil
}

func (a *App) StreamStates() map[string]*streams.StreamState {
	if r := a.graph.streams.Load(); r != nil {
		return r.States()
	}
	return nil
}

func (a *App) streamInvocation(parsed streams.Stream) (programs.Invocation, error) {
	rec, ok, err := a.trustedRecord(parsed.Name)
	if err != nil {
		return programs.Invocation{}, err
	}
	sum, err := programs.Checksum(parsed.Program.Executable)
	if err != nil {
		return programs.Invocation{}, fmt.Errorf("its executable can't be read: %w", err)
	}
	if !ok || rec.Stream == nil || rec.Stream.Executable != sum {
		return programs.Invocation{}, said.Errorf("its executable isn't the one you trusted: review it with `%s`", said.Cmd("streams", "trust", parsed.Name))
	}
	vars := map[string]string{}
	if err := a.secretEnv(Streams.Noun(), parsed.Name, parsed.Program.Secrets, vars); err != nil {
		return programs.Invocation{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return programs.Invocation{}, err
	}
	dir := a.Layout.StreamData(parsed.Name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return programs.Invocation{}, err
	}
	return programs.Invocation{Executable: parsed.Program.Executable, Args: parsed.Program.Args, Dir: dir, Env: programs.Environment(home, a.Layout.Config(), vars),
		StopGrace: parsed.Program.StopGrace}, nil
}

func (v *StreamFacts) stand() {
	switch {
	case !v.Problem.IsZero():
		v.State, v.Health = "broken", runstatus.HealthError
	case !v.Trusted:
		v.State, v.Health = "untrusted", runstatus.HealthAttention
	case !v.Enabled:
		v.State, v.Health = "paused", runstatus.HealthNone
	case v.Held != "":
		v.State, v.Health = "held", runstatus.HealthNone
	case !v.Error.IsZero():
		v.State, v.Health = "failing", runstatus.HealthError
	default:
		v.State, v.Health = "ok", runstatus.HealthOK
	}
}

type dismissedStreamError struct{ Name string }

func (c *dismissedStreamError) Apply(g *graph) error {
	if r := g.streams.Load(); r == nil || !r.Dismiss(c.Name) {
		return errors.New("the stream " + c.Name + " has no error to dismiss")
	}
	return nil
}

func (a *App) DismissStreamError(name string) error { return a.change(&dismissedStreamError{name}) }
