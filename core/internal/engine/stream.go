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
func (x *stream) Store() Store                { return Streams }
func (x *stream) Section() string             { return Streams.Name() }
func (x *stream) secretPrefix() string        { return Streams.Noun() }
func (x *stream) secrets() []programs.Secret  { return x.parsed.Program.Secrets }
func (x *stream) turnOn(*App) (TurnOn, error) { return TurnOn{}, nil }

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

func (s *streamStore) node(_ *graph, name string) owner { return &Stream{name: name} }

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

type Stream struct {
	name    string
	defined atomic.Pointer[streamDefinition]
	failing atomic.Pointer[said.Text]
	links
	installationState
	met
}

type streamDefinition struct {
	parsed   *streams.Stream
	unusable *problem.Problem
	paused   bool
}

func (s *Stream) Name() string             { return s.name }
func (s *Stream) Key() string              { return dependencyKey(s) }
func (s *Stream) Target() runstatus.Target { return runstatus.Target{Stream: s.name}.Aimed("") }
func (s *Stream) Named() said.Text         { return said.T("its stream " + s.name) }

func (*Stream) called() string { return "stream" }

func (*Stream) replay(occurrence.Listening, string, time.Time) (iter.Seq[occurrence.Expected], bool) {
	return nil, false
}

func (s *Stream) paused(a *App) string {
	if found, err := a.FindStream(s.name); err == nil {
		if on, err := a.Enabled(StreamInstallation(found)); err == nil && !on {
			return "paused"
		}
	}
	return ""
}

func (s *Stream) view(a *App, users dependents) StreamFacts {
	v := StreamFacts{Name: s.name, Dependents: users.on(s)}
	def := s.defined.Load()
	if p := s.unloaded(def); p != nil {
		v.Problem, v.Fix = said.T("it ", p.What), p.Fix
		v.stand(s)
		return v
	}
	found := *def.parsed
	v.Path, v.Description, v.Mode, v.Program = found.Path, found.Description, found.Mode, programView(a, Streams.Noun(), found.Program)
	nodes := needsBelow(s)
	untrusted := untrustedIn(nodes)
	v.Dependencies, v.Undeclared = a.dependencyRows(nodes, untrusted...), StreamUndeclared(found)
	v.Held = a.streamHeld(s)
	if found.Mode == streams.ModePoll {
		v.Interval, v.Timeout = settings.DurationText(found.Interval), settings.DurationText(found.Timeout)
	}
	v.Enabled, _ = a.Enabled(StreamInstallation(found))
	rv, _ := s.review()
	v.Changes = rv.Changes
	switch why, p := s.trustState(); {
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
	v.stand(s)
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

func (s *Stream) describe(a *App, r *DependencyFacts) {
	v := s.view(a, dependents{})
	v.Dependencies = nil
	r.Stream = &v
}

func (*Stream) outcome() runstatus.Outcome { return "" }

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
		s, _ := known(g, &Stream{name: name})
		out[i] = s.view(a, users)
	}
	return out, nil
}

func (s *Stream) held() bool { d := s.defined.Load(); return d != nil && d.paused }

func (s *Stream) define(g *graph) {
	a := g.current()
	d := streamDefinition{paused: s.paused(a) != ""}
	x, unusable := a.loaded(Streams, s.name)
	var below Dependencies
	if d.unusable = unusable; x != nil {
		parsed := x.(*stream).parsed
		d.parsed = &parsed
		s.approve(a, x)
		below = programDependencies(parsed.Program)
	}
	s.link(g.nodes(below))
	s.defined.Store(&d)
}

func (s *Stream) unloaded(d *streamDefinition) *problem.Problem {
	if d == nil {
		return notLoaded()
	}
	return d.unusable
}

func (s *Stream) Problems() []problem.Problem {
	d, name := s.defined.Load(), s.name
	if d == nil {
		return nil
	}
	var out []problem.Problem
	p := d.unusable
	if p == nil {
		_, p = s.trustState()
	}
	if p == nil && d.paused {
		p = &problem.Problem{What: said.T("is paused"), Fix: said.T(said.Cmd("streams", "resume", name)), Severity: problem.Error}
	}
	if p != nil {
		blocked := *p
		blocked.What, blocked.Blocks = said.T("the stream "+name+" ", p.What), true
		out = append(out, blocked)
	}
	if failing := s.failing.Load(); failing != nil && !failing.IsZero() {
		out = append(out, problem.Problem{What: said.T("the stream "+name+" is failing: ", *failing), Severity: problem.Error})
	}
	return out
}

func (a *App) streamHeld(s *Stream) string {
	for _, n := range needsBelow(s) {
		if _, app := n.to.(*ExternalApp); app && !n.off {
			if by := a.heldBy(n.to.Name()); len(by) > 0 {
				return heldText(n.to.Name(), by)
			}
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
	rec := a.graph.trustRecord(parsed.Name)
	sum, err := programs.Checksum(parsed.Program.Executable)
	if err != nil {
		return programs.Invocation{}, fmt.Errorf("its executable can't be read: %w", err)
	}
	if rec == nil || rec.Stream == nil || rec.Stream.Executable != sum {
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

func (v *StreamFacts) stand(s *Stream) {
	switch {
	case !v.Problem.IsZero():
		v.State = "broken"
	case !v.Trusted:
		v.State = "untrusted"
	case !v.Enabled:
		v.State = "paused"
	case v.Held != "":
		v.State = "held"
	case !v.Error.IsZero():
		v.State = "failing"
	default:
		v.State = "ok"
	}
	if v.Health = runstatus.HealthNone; v.State != "paused" && v.State != "held" {
		var reasons []runstatus.Reason
		for _, p := range problemsBelow(s) {
			reasons = append(reasons, reasonOf(p))
		}
		v.Health = runstatus.HealthOf(reasons, true)
	}
}

type dismissedStreamError struct{ Name string }

func (c *dismissedStreamError) Apply(g *graph) error {
	r := g.streams.Load()
	if r == nil || !r.Dismiss(c.Name) {
		return errors.New("the stream " + c.Name + " has no error to dismiss")
	}
	g.readStreams(r.States())
	return nil
}

func (g *graph) readStreams(states map[string]*streams.StreamState) {
	a := g.current()
	for _, s := range installed[*Stream](g) {
		var failing *said.Text
		if st := states[s.name]; st != nil && a.streamHeld(s) == "" {
			f := st.Failing()
			failing = &f
		}
		s.failing.Store(failing)
	}
}

func (a *App) DismissStreamError(name string) error { return a.change(&dismissedStreamError{name}) }

func readAppRunning(ctx context.Context, a *App, o *ExternalApp) error {
	d, err := a.FindExternalApp(o.name)
	if err != nil || !a.graph.neededRunning(o) || len(a.heldBy(o.name)) > 0 || a.appScriptsTrusted(d) != nil {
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

func (g *graph) neededRunning(o *ExternalApp) bool {
	return slices.ContainsFunc(installed[*Stream](g), func(s *Stream) bool {
		return slices.ContainsFunc(needsBelow(s), func(n need) bool { return n.edge == edge{o, false} })
	})
}
