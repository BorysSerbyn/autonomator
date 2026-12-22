package engine

import (
	"context"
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
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type streamDefinition struct {
	streams.Definition
	Approval trust.Approval
}

func (x *streamDefinition) Settings() []settings.Setting {
	return nil
}
func (x *streamDefinition) Store() Store                      { return Streams }
func (x *streamDefinition) Section() string                   { return Streams.Name() }
func (x *streamDefinition) secretPrefix() string              { return Streams.Noun() }
func (x *streamDefinition) secrets() []programs.Secret        { return x.Secrets }
func (x *streamDefinition) turnOn(*App) (TurnOn, error)       { return TurnOn{}, nil }
func (x *streamDefinition) approved() (trust.Approval, error) { return x.Approval, nil }

func streamApproval(d streams.Definition) trust.Approval {
	tp := &trust.Stream{Program: trust.Program{Executable: d.Checksum, Description: programs.ChecksumText(d.Source())}}
	for _, s := range d.Secrets {
		tp.Secrets = append(tp.Secrets, s.Name)
	}
	for _, e := range d.Events {
		if tp.Events == nil {
			tp.Events = map[string]string{}
		}
		tp.Events[e.Type] = e.Label
	}
	return trust.Approval{Stream: tp}
}

type streamStore struct{ place }

func (s *streamStore) node(_ *graph, name string) UserDefined { return newStream(name) }

func newStream(name string) *Stream { return &Stream{Installed: Installed{store: Streams, name: name}} }

func (x *streamDefinition) executables() map[string]string {
	return map[string]string{x.Executable: x.Checksum}
}

func (s *streamStore) read(l Layout, name string) (Installation, error) {
	return approvedStream(streams.ReadIn(s.dir(l), name))
}

func (s *streamStore) placed(l Layout, x Installation, staged string) (Installation, error) {
	return approvedStream(streams.Placed(s.dir(l), x.(*streamDefinition).Definition, staged))
}

func approvedStream(d streams.Definition, err error) (Installation, error) {
	if err != nil {
		return nil, err
	}
	return &streamDefinition{d, streamApproval(d)}, nil
}

func (s *streamStore) parse(name, from string, raw []byte) (Installation, error) {
	d, err := streams.Parse(name, from, string(raw))
	return &streamDefinition{Definition: d}, err
}

func (s *streamStore) define(_ context.Context, a *App, x Installation, staged string, replace bool) (Defined, error) {
	if err := a.secretNameFree(Streams, x.Name(), x.(*streamDefinition).Secrets); err != nil {
		return Defined{}, err
	}
	if err := a.written(x, staged, replace, false); err != nil {
		return Defined{}, err
	}
	done := Defined{Path: s.file(a.Layout, x.Name()), Undeclared: streamUndeclared(x.(*streamDefinition).Definition)}
	n, _ := a.graph.at(Streams, x.Name()).(*Stream)
	if !replace || n == nil {
		return done, nil
	}
	for _, h := range a.graph.dependents().on(n) {
		l, ok := a.graph.installedOwner(h.Name).(listener)
		if !ok {
			continue
		}
		if err := l.checkListening(); err != nil {
			done.Unheard = append(done.Unheard, Unheard{h.Name, err.Error()})
		}
	}
	return done, nil
}

func (s *streamStore) stage(l Layout, x Installation) (string, error) {
	return streams.Stage(s.dir(l), x.(*streamDefinition).Definition)
}

func (s *streamStore) write(l Layout, x Installation, staged string) error {
	return streams.Write(s.dir(l), x.(*streamDefinition).Definition, staged)
}

func (s *streamStore) remove(l Layout, name string) error { return streams.Delete(s.dir(l), name) }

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

type Stream struct {
	Installed
	definition atomic.Pointer[streamDefinition]
	paused     atomic.Pointer[pause]
	read       atomic.Pointer[streams.StreamState]
	seen       atomic.Pointer[streams.Seen]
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

func (s *Stream) present() bool { return hasFile(s) }

func (s *Stream) defined() Installation {
	if def := s.definition.Load(); def != nil {
		return def
	}
	return nil
}

func (s *Stream) take(x Installation, why *unloaded) bool {
	def, _ := x.(*streamDefinition)
	return takeInto(&s.Installed, &s.definition, def, why)
}

func (s *Stream) needs() Dependencies {
	if def := s.definition.Load(); def != nil {
		return programDependencies(s.name, def.Program)
	}
	return nil
}

func (s *Stream) edges() []edge {
	if s.g == nil {
		return nil
	}
	return s.g.lookup(s.needs())
}

func (s *Stream) Below() []statustree.Node { return below(s.edges()) }
func (s *Stream) Target() runstatus.Target { return runstatus.Target{Stream: s.name}.Aimed("") }
func (s *Stream) Named() said.Text         { return said.T("its stream " + s.name) }

const streamKey = "stream:"

func (s *Stream) Key() string { return streamKey + s.Name() }

func (s *Stream) view(a *App, users dependents) StreamFacts {
	v := StreamFacts{Name: s.name, Dependents: users.on(s), Enabled: true, Node: statustree.NewTree(time.Now()).Describe(s)}
	def := s.definition.Load()
	if def == nil {
		v.Problems = problem.Reasons(statustree.Reaching(s))
		return v
	}
	found := def.Definition
	v.FileFacts, v.Mode, v.Program = fileFacts(found.File), found.Mode, programView(a, Streams.Noun(), found.Name(), found.Program)
	nodes := needsBelow(s)
	untrusted := untrustedIn(nodes)
	v.Dependencies, v.Undeclared, v.Unmet = a.dependencyRows(nodes, untrusted...), streamUndeclared(found), unmetWhats(statustree.Unmet(s.Below()))
	v.Held = s.appHeldClosed()
	if found.Mode == streams.ModePoll {
		v.Interval, v.Timeout = settings.DurationText(found.Interval), settings.DurationText(found.Timeout)
	}
	v.Enabled = s.enabled()
	rv := s.reviewOf(def)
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

type streamAsked struct{ Name string }

func (a *App) StreamView(name string) (StreamFacts, error) {
	return answered[StreamFacts](a, &streamAsked{name})
}

func (q *streamAsked) answer(_ context.Context, g *graph) (any, error) {
	x, err := g.app.find(Streams, q.Name)
	if err != nil {
		return StreamFacts{}, err
	}
	v := g.at(Streams, q.Name).(*Stream).view(g.app, g.dependents())
	v.Source = x.Source()
	return v, nil
}

type streamsListed struct{}

func (a *App) ListStreams() (Listed[StreamFacts], error) {
	return answered[Listed[StreamFacts]](a, &streamsListed{})
}

func (*streamsListed) answer(_ context.Context, g *graph) (any, error) {
	users := g.dependents()
	return listedIn(g, func(s *Stream, _ Installation) StreamFacts { return s.view(g.app, users) })
}

func (s *Stream) pausing() *atomic.Pointer[pause] { return &s.paused }

func (s *Stream) enabled() bool { return s.paused.Load() == nil }

func (s *Stream) unusable() *problem.Problem {
	def := s.definition.Load()
	if p := s.notLoading(def != nil); p != nil {
		return p
	}
	if p := s.reviewOf(def).Problem; p != nil {
		return p
	}
	if !s.enabled() {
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
	if !s.enabled() {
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
	Paused *pause               `json:"paused,omitempty"`
	Read   *streams.StreamState `json:"read,omitempty"`
}

func (s *Stream) saved() any {
	v := savedStream{savedInstallation: s.kept(), Paused: s.paused.Load(), Read: s.read.Load()}
	if v.empty() && v.Paused == nil && v.Read == nil {
		return nil
	}
	return v
}

func (s *Stream) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedStream](states, key)
	s.keep(v.savedInstallation)
	s.paused.Store(v.Paused)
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

type listener interface{ checkListening() error }

func streamUndeclared(parsed streams.Definition) bool { return len(parsed.Events) == 0 }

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
	return s, ok && a.graph.at(Streams, name) == nil
}

func (a *App) hearsBuiltIn(name string) bool {
	_, ok := a.heardBuiltIn(name)
	return ok
}

func (a *App) heardEvents(name string) (streams.Events, error) {
	if s, ok := a.heardBuiltIn(name); ok {
		return s.Events, nil
	}
	x, err := a.find(Streams, name)
	if err != nil {
		return nil, err
	}
	return x.(*streamDefinition).Events, nil
}

func (a *App) openProgram(parsed *streamDefinition) func() (streams.Lines, error) {
	return func() (streams.Lines, error) {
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
			_, err := programs.Exec(ctx, programs.Invocation{Executable: parsed.Executable, Checksum: parsed.Checksum, Args: parsed.Args, Dir: dir, Env: env,
				Stdout: w, Log: logWriter{"stream " + parsed.Name()}, StopGrace: parsed.StopGrace})
			return notTrusted(err, parsed)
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
