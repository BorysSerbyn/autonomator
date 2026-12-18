package engine

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"os"
	"slices"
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
	o := a.graph.object(s).(*streamObject)
	nodes := needsBelow(o)
	untrusted := untrustedIn(nodes)
	v.Dependencies, v.Undeclared = a.dependencyRows(nodes, untrusted...), StreamUndeclared(found)
	v.Held = a.streamHeld(o)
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

type streamsAsked struct{ Names []string }

func (a *App) StreamViews(names []string) ([]StreamFacts, error) {
	return answered[[]StreamFacts](a, &streamsAsked{names})
}

func (a *App) StreamView(name string) (StreamFacts, error) {
	return first(a.StreamViews([]string{name}))
}

func (q *streamsAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.current()
	users := g.dependents()
	out := make([]StreamFacts, len(q.Names))
	for i, name := range q.Names {
		out[i] = Stream{name}.view(a, users)
	}
	return out, nil
}

type streamObject struct {
	def     Stream
	defined atomic.Pointer[streamDefinition]
	failing atomic.Pointer[said.Text]
	links
	installationState
}

type streamDefinition struct {
	unusable *problem.Problem
	paused   bool
}

func (s Stream) object() object { return &streamObject{def: s} }

func (o *streamObject) Name() string             { return o.def.name }
func (o *streamObject) Target() runstatus.Target { return o.def.Target() }
func (o *streamObject) Key() string              { return objectKey(o.def) }
func (o *streamObject) definition() Dependency   { return o.def }

func (o *streamObject) held() bool { d := o.defined.Load(); return d != nil && d.paused }

func (o *streamObject) define(a *App) {
	d := streamDefinition{paused: o.def.paused(a) != ""}
	x, unusable := a.loaded(Streams, o.def.name)
	if d.unusable = unusable; x != nil {
		o.approve(a, x)
	}
	o.defined.Store(&d)
}

func (o *streamObject) Problems() []problem.Problem {
	d, name := o.defined.Load(), o.def.name
	if d == nil {
		return nil
	}
	var out []problem.Problem
	p := d.unusable
	if p == nil {
		_, p = o.trustState()
	}
	if p == nil && d.paused {
		p = &problem.Problem{What: said.T("is paused"), Fix: said.T(said.Cmd("streams", "resume", name)), Severity: problem.Error}
	}
	if p != nil {
		blocked := *p
		blocked.What, blocked.Blocks = said.T("the stream "+name+" ", p.What), true
		out = append(out, blocked)
	}
	if failing := o.failing.Load(); failing != nil && !failing.IsZero() {
		out = append(out, problem.Problem{What: said.T("the stream "+name+" is failing: ", *failing), Severity: problem.Error})
	}
	return out
}

func (a *App) streamHeld(o *streamObject) string {
	for _, n := range needsBelow(o) {
		if by := a.heldBy(n.to.Name()); n.Dependency() == (ExternalApp{n.to.Name()}) && !n.off && len(by) > 0 {
			return heldText(n.to.Name(), by)
		}
	}
	return ""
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
	g.object(Stream{c.Name}).(*streamObject).failing.Store(nil)
	return nil
}

func (g *graph) readStreams(states map[string]*streams.StreamState) {
	a := g.current()
	for _, o := range installed[*streamObject](g) {
		var failing *said.Text
		if st := states[o.def.name]; st != nil && a.streamHeld(o) == "" {
			f := st.Failing()
			failing = &f
		}
		o.failing.Store(failing)
	}
}

func (a *App) DismissStreamError(name string) error { return a.change(&dismissedStreamError{name}) }

func readAppRunning(ctx context.Context, a *App, n Node) error {
	o := n.(*externalAppObject)
	d, err := a.FindExternalApp(o.def.name)
	if err != nil || !a.graph.neededRunning(o) || len(a.heldBy(o.def.name)) > 0 || a.appScriptsTrusted(d) != nil {
		o.stopped.Store(nil)
		return nil
	}
	running, err := a.running.Check(ctx, d)
	if err != nil {
		return err
	}
	stopped := !running
	o.stopped.Store(&stopped)
	return nil
}

func (g *graph) neededRunning(o *externalAppObject) bool {
	return slices.ContainsFunc(installed[*streamObject](g), func(s *streamObject) bool {
		return slices.ContainsFunc(needsBelow(s), func(n need) bool { return n.edge == edge{o, false} })
	})
}
