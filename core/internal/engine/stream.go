package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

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

func (x *stream) approval(a *App) (trust.Approval, error) {
	sum, err := a.files.Sum(x.Executable)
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

func (s *streamStore) node(_ *graph, name string) UserDefined { return newStream(name) }

func newStream(name string) *Stream { return &Stream{Installed: Installed{store: Streams, name: name}} }

func (s *streamStore) load(a *App) ([]Installation, []installation.Broken, error) {
	return placeLoad(a, s)
}

func (s *streamStore) read(a *App, name string) (Installation, error) {
	return s.parsed(a, name, func(path string, raw []byte) (Installation, error) {
		parsed, err := streams.Parse(name, path, string(raw))
		if err != nil {
			return nil, err
		}
		if err := a.placed(path, "executable", &parsed.Executable); err != nil {
			return nil, err
		}
		return &stream{parsed}, nil
	})
}

func (s *streamStore) parse(name, from string, raw []byte) (Installation, error) {
	parsed, err := streams.Parse(name, from, string(raw))
	return &stream{parsed}, err
}

func (s *streamStore) define(_ context.Context, a *App, x Installation, staged string, replace bool) (Defined, error) {
	if err := a.secretNameFree(Streams, x.Name(), x.(*stream).Secrets); err != nil {
		return Defined{}, err
	}
	path, err := a.written(x, staged, replace, false)
	return Defined{Path: path}, err
}

func (s *streamStore) stage(a *App, x Installation) (string, error) {
	return streams.Stage(s.dir(a.Layout), x.(*stream).Definition)
}

func (s *streamStore) write(a *App, x Installation, staged string) (string, []string, error) {
	return writeFolder(a, s.place, x.Name(), x.(*stream).Definition, streams.Write, staged)
}

func (s *streamStore) remove(a *App, name string) (string, []string, error) {
	return removeFolder(a, s.place, name, streams.Delete)
}

func (s *streamStore) Read(t *templates.Template, path, text string) error {
	parsed, err := streams.Parse(t.Name, path, text)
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
	Installed
	read atomic.Pointer[streams.StreamState]
	seen atomic.Pointer[streams.Seen]
	met
}

func (s *Stream) define(g *graph) { openSeen(g, s.name, &s.seen) }

func openSeen(g *graph, stream string, seen *atomic.Pointer[streams.Seen]) {
	if seen.Load() != nil {
		return
	}
	opened, err := streams.OpenSeen(g.app.Layout.Seen(stream))
	if err != nil {
		logf("%s: the events it has seen can't all be read: %v", stream, err)
	}
	seen.Store(&opened)
}

func seenIn(seen *atomic.Pointer[streams.Seen]) streams.Seen {
	if s := seen.Load(); s != nil {
		return *s
	}
	return streams.Seen{}
}

func (s *Stream) seenEvents() streams.Seen { return seenIn(&s.seen) }

func (s *Stream) forgotten(*graph) error { return s.seenEvents().DropAll() }

func (s *Stream) definition() (streams.Definition, *problem.Problem) {
	x, p := s.loaded()
	if p != nil {
		return streams.Definition{}, p
	}
	return x.(*stream).Definition, nil
}

func (s *Stream) edges() []edge {
	d, p := s.definition()
	if p != nil {
		return nil
	}
	return s.g.lookup(programDependencies(s.name, d.Program))
}

func (s *Stream) Below() []statustree.Node { return below(s.edges()) }
func (s *Stream) Target() runstatus.Target { return runstatus.Target{Stream: s.name}.Aimed("") }
func (s *Stream) Named() said.Text         { return said.T("its stream " + s.name) }

const streamKey = "stream:"

func (s *Stream) Key() string { return streamKey + s.Name() }

func (s *Stream) view(a *App, users dependents) StreamFacts {
	v := StreamFacts{Name: s.name, Dependents: users.on(s), Enabled: true, Node: statustree.NewTree(time.Now()).Describe(s)}
	found, p := s.definition()
	if p != nil {
		v.Problems = problem.Reasons(statustree.Reaching(s))
		return v
	}
	v.FileFacts, v.Mode, v.Program = fileFacts(found.File), found.Mode, programView(a, Streams.Noun(), found.Name(), found.Program)
	nodes := needsBelow(s)
	untrusted := untrustedIn(nodes)
	v.Dependencies, v.Undeclared, v.Unmet = a.dependencyRows(nodes, untrusted...), StreamUndeclared(found), unmetWhats(statustree.Unmet(s.Below()))
	v.Held = s.appHeldClosed()
	if found.Mode == streams.ModePoll {
		v.Interval, v.Timeout = settings.DurationText(found.Interval), settings.DurationText(found.Timeout)
	}
	v.Enabled = !s.paused()
	rv := s.review()
	v.Changes, v.Trusted = rv.Changes, rv.Problem == nil && len(untrusted) == 0
	v.Problems = reasonsWithUntrusted(statustree.Reaching(s), untrusted)
	if st := s.read.Load(); st != nil {
		v.LastPollAt, v.StartedAt, v.LastEventAt = st.LastPollAt, st.StartedAt, st.LastEventAt
		if !st.Failing().IsZero() && v.Held == "" {
			v.FailedAt = st.ErrorAt
		}
	}
	if len(found.Events) > 0 {
		v.Events = a.streamEvents(found)
	}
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

func (*Stream) called() string             { return "stream" }
func (*Stream) outcome() runstatus.Outcome { return "" }

type streamsAsked struct{ Names []string }

func (a *App) StreamViews(names []string) ([]StreamFacts, error) {
	return answered[[]StreamFacts](a, &streamsAsked{names})
}

func (a *App) StreamView(name string) (StreamFacts, error) {
	return first(a.StreamViews([]string{name}))
}

func (q *streamsAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.app
	users := g.dependents()
	out := make([]StreamFacts, len(q.Names))
	for i, name := range q.Names {
		s, _ := known(g, newStream(name))
		out[i] = s.view(a, users)
	}
	return out, nil
}

func (a *App) ListStreams() (Listed[StreamFacts], error) { return listedBy[StreamFacts](a, Streams) }

func (s *streamStore) listed(g *graph) (any, error) {
	users := g.dependents()
	return listedIn(g, s, func(n *Stream, _ Installation) StreamFacts { return n.view(g.app, users) })
}

func (s *Stream) paused() bool {
	x, p := s.loaded()
	if p != nil {
		return false
	}
	on, err := s.g.app.Enabled(x)
	return err == nil && !on
}

func (s *Stream) unusable() *problem.Problem {
	if _, p := s.loaded(); p != nil {
		return p
	}
	if p := s.review().Problem; p != nil {
		return p
	}
	if s.paused() {
		return &problem.Problem{What: said.T("is paused"), Fix: said.T(said.Cmd("streams", "resume", s.name)), Severity: problem.Error}
	}
	return nil
}

func (s *Stream) Verdict() statustree.Verdict {
	if p := s.unusable(); p != nil {
		return statustree.Verdict{Problems: []problem.Problem{blocks(s, *p)}}
	}
	return statustree.Verdict{}
}

func (s *Stream) Combined(offered []any) []problem.Problem {
	if s.paused() {
		return nil
	}
	var out []problem.Problem
	held := false
	for _, o := range offered {
		app, ok := o.(appOffer)
		if !ok || !s.needsRunning(app.name) {
			continue
		}
		held = held || len(app.heldBy) > 0
		if app.closed && len(app.heldBy) == 0 {
			out = append(out, problem.Problem{What: said.T("the stream " + s.name + " needs the app " + app.name + " running, and it isn't"), Fix: said.T(said.Cmd("apps", "open", app.name)), Severity: problem.Error})
		}
	}
	if st := s.read.Load(); st != nil && !held {
		if failing := st.Failing(); !failing.IsZero() {
			out = append(out, problem.Problem{What: said.T("the stream "+s.name+" is failing: ", failing), Severity: problem.Error})
		}
	}
	return out
}

type savedStream struct {
	savedInstallation
	Read *streams.StreamState `json:"read,omitempty"`
}

func (s *Stream) saved() any {
	v := savedStream{savedInstallation: savedInstallation{Trust: s.trusted.Load()}, Read: s.read.Load()}
	if v.Read == nil && v.Trust == nil {
		return nil
	}
	return v
}

func (s *Stream) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedStream](states, key)
	s.trusted.Store(v.Trust)
	s.read.Store(v.Read)
	return err
}

func (s *Stream) appHeldClosed() string {
	for _, n := range needsBelow(s) {
		if e, ok := n.to.(*ExternalApp); ok && !n.off {
			if by := e.holders(); len(by) > 0 {
				return heldText(e.name, by)
			}
		}
	}
	return ""
}

func (a *App) AddStream(ctx context.Context, name, from string, replace bool) (streams.Definition, error) {
	if _, err := a.define(ctx, Streams, name, from, "", replace); err != nil {
		return streams.Definition{}, err
	}
	x, err := a.find(Streams, name)
	if err != nil {
		return streams.Definition{}, err
	}
	return x.(*stream).Definition, nil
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

func (s *Stream) needsRunning(app string) bool {
	return slices.ContainsFunc(s.edges(), func(e edge) bool { return !e.off && e.to.Key() == appKey+app })
}

func doing(s streams.Stream) string {
	if b, ok := builtIn(s.Name); ok {
		return b.doing
	}
	return s.Name
}

func (x *stream) needs(*App) Dependencies { return programDependencies(x.Name(), x.Program) }
