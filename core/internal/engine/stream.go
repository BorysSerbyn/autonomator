package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/userfiles"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type stream struct{ streams.Definition }

func (x *stream) Settings() []settings.Setting {
	return settings.StreamSettings(settingKey(Streams.Name(), x.Name(), ""))
}
func (x *stream) Store() Store                { return Streams }
func (x *stream) Section() string             { return Streams.Name() }
func (x *stream) secretPrefix() string        { return Streams.Noun() }
func (x *stream) secrets() []programs.Secret  { return x.Secrets }
func (x *stream) turnOn(*App) (TurnOn, error) { return TurnOn{}, nil }

func (x *stream) approval(*App) (trust.Approval, error) {
	sum, err := programs.Checksum(x.Executable)
	if err != nil {
		return trust.Approval{}, fmt.Errorf("its executable can't be read: %w", err)
	}
	tp := &trust.Stream{Program: trust.Program{Executable: sum, Description: programs.ChecksumText(x.Source())}}
	for _, s := range x.Secrets {
		tp.Secrets = append(tp.Secrets, s.Name)
	}
	for _, e := range x.Events {
		if tp.Events == nil {
			tp.Events = map[string]string{}
		}
		tp.Events[e.Type] = e.Label
	}
	return trust.Approval{Stream: tp}, nil
}

type streamStore struct{ place }

func (s *streamStore) node(_ *graph, name string) owner { return &Stream{name: name} }

func (s *streamStore) load(l Layout) ([]Installation, []installation.Broken, error) {
	set, err := read.Streams(l.Streams())
	return folderLoad(set, err, func(parsed streams.Definition) Installation { return &stream{parsed} })
}

func (s *streamStore) add(a *App, w userfiles.Writers, name, from string, replace bool) (string, error) {
	added, err := a.AddStream(w, name, from, replace)
	return added.Path(), err
}

func (s *streamStore) writer(w userfiles.Writers) userfiles.Writer { return w.Streams }

func (s *streamStore) Read(t *templates.Template, path, text string) error {
	parsed, err := read.Stream(t.Name, path, text)
	if err != nil {
		return err
	}
	t.Describe(parsed.Description())
	t.Events = []string{}
	for _, e := range parsed.Events {
		t.Events = append(t.Events, e.Type)
	}
	t.Executables = []string{programs.Beside(path, parsed.Executable)}
	t.Brings(Apps.Noun(), templates.AppNames(parsed.Program)...)
	return nil
}

func StreamInstallation(parsed streams.Definition) Installation { return &stream{parsed} }

type Stream struct {
	name    string
	defined atomic.Pointer[streamDefinition]
	failing atomic.Pointer[said.Text]
	links
	installationState
	met
}

type streamDefinition struct {
	listed   *listing
	unusable *problem.Problem
	paused   bool
}

func (s *Stream) Name() string             { return s.name }
func (s *Stream) Key() string              { return dependencyKey(s) }
func (s *Stream) Target() runstatus.Target { return runstatus.Target{Stream: s.name}.Aimed("") }
func (s *Stream) Named() said.Text         { return said.T("its stream " + s.name) }

func (*Stream) called() string { return "stream" }

func (s *Stream) view(a *App, users dependents) StreamFacts {
	v := StreamFacts{Name: s.name, Dependents: users.on(s), Enabled: true}
	def := s.defined.Load()
	if def == nil || def.unusable != nil {
		v.Problems = problem.Reasons(statustree.ProblemsBelow(s))
		v.stand()
		return v
	}
	found := def.listed.x.(*stream).Definition
	v.FileFacts, v.Mode, v.Program = fileFacts(found.File), found.Mode, programView(a, Streams.Noun(), found.Name(), found.Program)
	nodes := needsBelow(s)
	untrusted := untrustedIn(nodes)
	v.Dependencies, v.Undeclared, v.Unmet = a.dependencyRows(nodes, untrusted...), StreamUndeclared(found), unmetWhats(statustree.Unmet(s.Below()))
	v.Held = a.streamHeld(s)
	if found.Mode == streams.ModePoll {
		v.Interval, v.Timeout = settings.DurationText(found.Interval), settings.DurationText(found.Timeout)
	}
	v.Enabled = !def.paused
	rv := s.review()
	v.Changes, v.Trusted = rv.Changes, rv.Problem == nil && len(untrusted) == 0
	v.Problems = reasonsWithUntrusted(statustree.ProblemsBelow(s), untrusted)
	failing := s.failing.Load()
	if st := a.StreamStates()[s.name]; st != nil {
		v.LastPollAt, v.StartedAt, v.LastEventAt = st.LastPollAt, st.StartedAt, st.LastEventAt
		if failing != nil && !failing.IsZero() {
			v.FailedAt = st.ErrorAt
		}
	}
	if len(found.Events) > 0 {
		v.Events = a.streamEvents(found)
	}
	v.stand()
	v.Actions.toggle(Streams.Name(), s.name, !v.Trusted, v.Enabled, v.Trusted)
	if v.Program != nil && len(v.Program.Secrets) > 0 {
		v.Actions.add("sign-in", "", s.name)
	}
	if v.FailedAt != nil {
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

func (s *Stream) Held() bool { d := s.defined.Load(); return d != nil && d.paused }

func (s *Stream) define(g *graph) {
	a := g.current()
	var d streamDefinition
	var x Installation
	var below Dependencies
	if d.listed, d.unusable = g.loaded(s, Streams); d.unusable == nil {
		x = d.listed.x
		on, err := a.Enabled(x)
		d.paused = err == nil && !on
		below = programDependencies(x.Name(), x.(*stream).Program)
	}
	s.approve(a, x)
	s.link(g.nodes(below))
	s.defined.Store(&d)
}

func (s *Stream) unusable() *problem.Problem {
	switch d := s.defined.Load(); {
	case d == nil:
		return notLoaded()
	case d.unusable != nil:
		return d.unusable
	}
	return s.review().Problem
}

func (s *Stream) Problems() []problem.Problem {
	name := s.name
	var out []problem.Problem
	p := s.unusable()
	if p == nil && s.Held() {
		p = &problem.Problem{What: said.T("is paused"), Fix: said.T(said.Cmd("streams", "resume", name)), Severity: problem.Error}
	}
	if p != nil {
		out = append(out, blocks(s, *p))
	}
	if failing := s.failing.Load(); failing != nil && !failing.IsZero() {
		out = append(out, problem.Problem{What: said.T("the stream "+name+" is failing: ", *failing), Severity: problem.Error})
	}
	return out
}

func (a *App) streamHeld(s *Stream) string {
	for _, n := range needsBelow(s) {
		if by := a.heldBy(n.to.Name()); len(by) > 0 && !n.off {
			return heldText(n.to.Name(), by)
		}
	}
	return ""
}

func (a *App) AddStream(w userfiles.Writers, name, from string, replace bool) (streams.Definition, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return streams.Definition{}, err
	}
	parsed, err := read.Stream(name, from, string(raw))
	if err != nil {
		return streams.Definition{}, err
	}
	if err := a.secretNameFree(Streams, name, parsed.Secrets); err != nil {
		return streams.Definition{}, err
	}
	path, err := addFolder(a, w.Streams, Streams, name, from, replace)
	parsed.File = parsed.At(path)
	return parsed, err
}

func (a *App) streamEvents(parsed streams.Definition) []StreamEventFacts {
	out := make([]StreamEventFacts, 0, len(parsed.Events))
	for _, e := range parsed.Events {
		hooks := []string{}
		for _, n := range installed[hearer](a.graph) {
			if n.hears(parsed.Name(), e.Type) {
				hooks = append(hooks, n.Name())
			}
		}
		out = append(out, StreamEventFacts{Type: e.Type, Label: e.Label, Hooks: hooks})
	}
	return out
}

type hearer interface {
	statustree.Node
	hears(stream, eventType string) bool
}

func StreamUndeclared(parsed streams.Definition) bool { return len(parsed.Events) == 0 }

func (a *App) Streams() ([]streams.Definition, []installation.Broken, error) {
	installations, broken, err := a.installed(Streams)
	var out []streams.Definition
	for _, x := range installations {
		out = append(out, x.(*stream).Definition)
	}
	return out, broken, err
}

func (a *App) FindStream(name string) (streams.Definition, error) {
	x, err := a.find(Streams, name)
	if err != nil {
		return streams.Definition{}, err
	}
	return x.(*stream).Definition, nil
}

type builtInStream struct {
	streams.Stream
	doing string
}

var builtInStreams = []builtInStream{
	{appevents.Stream, "tell hooks the app's events"},
	{pings.Stream, "listen for pings"},
}

func builtIn(name string) (builtInStream, bool) {
	i := slices.IndexFunc(builtInStreams, func(s builtInStream) bool { return s.Name == name })
	if i < 0 {
		return builtInStream{}, false
	}
	return builtInStreams[i], true
}

func (a *App) heardBuiltIn(name string) (builtInStream, bool) {
	s, ok := builtIn(name)
	return s, ok && !Streams.Exists(a, name)
}

func (a *App) hearsBuiltIn(name string) bool {
	_, ok := a.heardBuiltIn(name)
	return ok
}

func (a *App) heardEvents(name string) (streams.Events, error) {
	if s, ok := a.heardBuiltIn(name); ok {
		return s.Events, nil
	}
	found, err := a.FindStream(name)
	return found.Events, err
}

func (a *App) StreamStates() map[string]*streams.StreamState {
	if r := a.graph.streams.Load(); r != nil {
		return r.States()
	}
	return nil
}

func (a *App) openProgram(parsed streams.Definition) func() (streams.Lines, error) {
	return func() (streams.Lines, error) {
		rec := a.graph.trustRecord(parsed.Name())
		sum, err := programs.Checksum(parsed.Executable)
		if err != nil {
			return nil, fmt.Errorf("its executable can't be read: %w", err)
		}
		if rec == nil || rec.Stream == nil || rec.Stream.Executable != sum {
			return nil, said.Errorf("its executable isn't the one you trusted: review it with `%s`", said.Cmd("streams", "trust", parsed.Name()))
		}
		vars := map[string]string{}
		if err := a.secretEnv(Streams.Noun(), parsed.Name(), parsed.Secrets, vars); err != nil {
			return nil, err
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		dir := a.Layout.StreamData(parsed.Name())
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		return func(ctx context.Context, cursor string, w io.Writer) error {
			env := append(programs.Environment(home, a.Layout.Config(), vars), streams.CursorEnv+"="+cursor, streams.NameEnv+"="+parsed.Name())
			_, err := programs.Exec(ctx, programs.Invocation{Executable: parsed.Executable, Args: parsed.Args, Dir: dir, Env: env,
				Stdout: w, Log: logWriter{"stream " + parsed.Name()}, StopGrace: parsed.StopGrace})
			return err
		}, nil
	}
}

func (v *StreamFacts) stand() {
	v.Health = runstatus.HealthNone
	if v.Enabled && v.Held == "" {
		v.Health = statustree.Health(v.Problems, true)
		if why := statustree.Worst(v.Problems); why != nil {
			v.Worst = why.Text
		}
	}
}

type dismissedStreamError struct{ Name string }

func (c *dismissedStreamError) Apply(g *graph) error {
	r := g.streams.Load()
	if r == nil || !r.Dismiss(c.Name) {
		return errors.New("the stream " + c.Name + " has no error to dismiss")
	}
	if s, ok := known(g, &Stream{name: c.Name}); ok {
		s.failing.Store(nil)
	}
	if own := g.top().failing.Load(); own != nil {
		rest := maps.Clone(*own)
		delete(rest, c.Name)
		g.top().failing.Store(&rest)
	}
	return nil
}

func (a *App) DismissStreamError(name string) error { return a.change(&dismissedStreamError{name}) }

func readAppRunning(ctx context.Context, a *App, o *ExternalApp) error {
	streams := a.graph.neededRunning(o)
	d, err := a.FindExternalApp(o.name)
	if err != nil || !streams && !a.keptOpen(o) || len(a.heldBy(o.name)) > 0 || a.appScriptsTrusted(d) != nil {
		o.running.Store(nil)
		return nil
	}
	running, err := a.running.Check(ctx, d)
	if err != nil {
		return err
	}
	o.running.Store(&appRunning{running: running, streamsNeed: streams})
	return nil
}

func (g *graph) neededRunning(o *ExternalApp) bool {
	return slices.ContainsFunc(installed[*Stream](g), func(s *Stream) bool {
		return slices.ContainsFunc(needsBelow(s), func(n need) bool { return n.edge == edge{o, false} })
	})
}
