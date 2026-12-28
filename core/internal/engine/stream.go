package engine

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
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

func (x *streamDefinition) Store() Store                      { return Streams }
func (x *streamDefinition) Section() string                   { return Streams.Name() }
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

func (s *streamStore) node(name string) definedByFile { return newStream(name) }

func newStream(name string) *Stream {
	s := &Stream{}
	s.store, s.name = Streams, name
	return s
}

func (x *streamDefinition) executables() map[string]string {
	return map[string]string{x.Executable: x.Checksum}
}

func (s *streamStore) read(l Layout, name string) (Definition, error) {
	return approvedStream(streams.ReadIn(s.dir(l), name))
}

func (x *streamDefinition) placed(l Layout, staged string) (Installation, error) {
	return approvedStream(streams.Placed(Streams.folder(l), x.Definition, staged))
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

func (x *streamDefinition) define(ctx context.Context, a *App, staged string, replace bool, _ io.Writer) (Defined, error) {
	if err := a.secretNameFree(Streams, x.Name(), x.Secrets); err != nil {
		return Defined{}, err
	}
	if _, err := a.written(ctx, x, staged, replace); err != nil {
		return Defined{}, err
	}
	done := Defined{Path: Streams.file(a.Layout, x.Name()), Undeclared: streamUndeclared(x.Definition)}
	n, _ := a.graph.at(Streams, x.Name()).(*Stream)
	if !replace || n == nil {
		return done, nil
	}
	for _, h := range a.graph.dependents()[n] {
		l, ok := h.by.(listener)
		if !ok {
			continue
		}
		if err := l.checkListening(); err != nil {
			done.Unheard = append(done.Unheard, Unheard{h.by.Name(), err.Error()})
		}
	}
	return done, nil
}

func (x *streamDefinition) stage(l Layout) (string, error) {
	return streams.Stage(Streams.folder(l), x.Definition)
}

func (x *streamDefinition) write(l Layout, staged string) error {
	return streams.Write(Streams.folder(l), x.Definition, staged)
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
	installedWith[streamDefinition, *streamDefinition]
	paused value[pause]
	stateAndLog
	unmoved value[json.RawMessage]
}

func (s *Stream) joined(g *graph) {
	s.FromFile.joined(g)
	s.openLog(g, s, s.name)
}

func (s *Stream) dropLogs() error { return s.log().DropAll() }

func (s *Stream) Implies() desired.Says { return itself(s, false).Needing(s.needs()...) }

func (s *Stream) needs() Dependencies { return s.needsOf(s.definition.Load()) }

func (s *Stream) needsOf(def *streamDefinition) Dependencies {
	if def != nil {
		return programDependencies(s.name, def.Program)
	}
	return nil
}

func (s *Stream) Target() runstatus.Target { return runstatus.Target{Stream: s.name}.Aimed("") }
func (s *Stream) Named() said.Text         { return said.T("its stream " + s.name) }

const streamKey = "stream:"

func (s *Stream) Key() string { return streamKey + s.Name() }

func (s *Stream) view(a *App, users dependents) StreamFacts {
	v := StreamFacts{Name: s.name, Dependents: users.on(s), Enabled: true, Node: statusNow(s).Describe()}
	def := s.definition.Load()
	if def == nil {
		v.Problems = problem.Reasons(statustree.Reaching(statusNow(s)))
		return v
	}
	found := def.Definition
	v.FileFacts, v.Mode, v.Program = fileFacts(found.File), found.Mode, programView(lineTo[*SignIn](s), Streams, found.Name(), found.Program)
	nodes := needsBelow(s)
	untrusted := untrustedIn(nodes)
	v.Dependencies, v.Undeclared, v.Unmet = a.dependencyRows(nodes, untrusted...), streamUndeclared(found), unmetWhats(statustree.Unmet(statusesBelow(s)...))
	v.Held = s.appHeldClosed()
	if found.Mode == streams.ModePoll {
		v.Interval, v.Timeout = settings.DurationText(found.Interval), settings.DurationText(found.Timeout)
	}
	v.Enabled = s.enabled()
	rv := s.reviewOf(def)
	v.Changes, v.Trusted = rv.Changes, rv.Problem == nil && len(untrusted) == 0
	v.Problems = reasonsWithUntrusted(statustree.Reaching(statusNow(s)), untrusted)
	st := s.state()
	v.LastPollAt, v.StartedAt, v.LastEventAt = st.LastPollAt, st.StartedAt, s.log().LastEventAt()
	failing := s.log().Failing()
	if v.Held != "" {
		failing = nil
	}
	if failing != nil {
		v.FailedAt = &failing.Since
	}
	if len(found.Events) > 0 {
		v.Events = a.streamEvents(found)
	}
	v.Actions.toggle(Streams.Name(), s.name, !v.Trusted, v.Enabled, v.Trusted)
	if v.Program != nil && len(v.Program.Secrets) > 0 {
		v.Actions.add("sign-in", "", s.name)
	}
	if failing != nil {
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

func (*Stream) called() string { return "stream" }

type streamAsked struct{ Name string }

func (c *Client) StreamView(name string) (StreamFacts, error) {
	return answered[StreamFacts](c, &streamAsked{name})
}

func (q *streamAsked) answer(_ context.Context, g *graph) (any, error) {
	o, x, err := g.installationIn(Streams, q.Name)
	if err != nil {
		return StreamFacts{}, err
	}
	v := o.(*Stream).view(g.app, g.dependents())
	v.Source = x.Source()
	return v, nil
}

type streamsListed struct{}

func (c *Client) ListStreams() (Listed[StreamFacts], error) {
	return answered[Listed[StreamFacts]](c, &streamsListed{})
}

func (*streamsListed) answer(_ context.Context, g *graph) (any, error) {
	users := g.dependents()
	return listedIn(g, func(s *Stream, _ Installation) StreamFacts { return s.view(g.app, users) })
}

func (s *Stream) pausing() *value[pause] { return &s.paused }

func (s *Stream) enabled() bool { return s.paused.Load() == nil }

func (s *Stream) unusable() *problem.Problem {
	return s.unusableWith(evaluating.Now(s.file), s.unmoved.Load(), s.paused.Load())
}

func (s *Stream) unusableWith(file fileSays[streamDefinition], unmoved *json.RawMessage, paused *pause) *problem.Problem {
	switch {
	case file.unusable != nil:
		return file.unusable
	case unmoved != nil:
		return &problem.Problem{What: said.T("isn't read until the upgrade has moved where it had read to into its log, which it tries at each start"), Severity: problem.Error}
	case paused != nil:
		return &problem.Problem{What: said.T("is paused"), Fix: said.T(said.Cmd("streams", "resume", s.name)), Severity: problem.Error}
	}
	return nil
}

func (s *Stream) judged(file fileSays[streamDefinition], unmoved *json.RawMessage, paused *pause, failing *streams.Failure, hooks hooksGo) statustree.Verdict {
	file.unusable = s.unusableWith(file, unmoved, paused)
	v := file.judgedOf(s)
	v.Offers = &statustree.Offer{Of: s.offers(file.def)}
	v.Combines = streamAndItsApps{s.name, paused != nil, failing, s.needsOf(file.def)}
	return hooks.shownIn(v)
}

type streamAndItsApps struct {
	name    string
	paused  bool
	failing *streams.Failure
	needs   Dependencies
}

func (s streamAndItsApps) Combined(offered []any) []problem.Problem {
	if s.paused {
		return nil
	}
	var out []problem.Problem
	held := false
	for _, o := range offered {
		app, ok := o.(appOffer)
		if !ok || !slices.Contains(s.needs, desired.Line{To: app.key}) {
			continue
		}
		held = held || app.held
		if app.missing() {
			out = append(out, app.neededBy("the stream "+s.name))
		}
	}
	if s.failing != nil && !held {
		out = append(out, problem.Problem{What: said.T("the stream " + s.name + " is failing: " + s.failing.Error), Severity: problem.Error})
	}
	return out
}

type savedStream struct {
	savedInstallation
	Paused  *pause          `json:"paused,omitempty"`
	Unmoved json.RawMessage `json:"read,omitempty"`
}

func (s *Stream) saved() any {
	v := savedStream{savedInstallation: s.kept(), Paused: s.paused.Load()}
	if raw := s.unmoved.Load(); raw != nil {
		v.Unmoved = *raw
	}
	if v.empty() && v.Paused == nil && v.Unmoved == nil {
		return nil
	}
	return v
}

func (s *Stream) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedStream](states, key)
	s.keep(v.savedInstallation)
	s.paused.Store(v.Paused)
	if v.Unmoved != nil {
		s.unmoved.Store(&v.Unmoved)
	}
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
	return s, ok && !a.graph.dataFolder().has(streamKey+name)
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
		if err := a.secretEnv(Streams, parsed.Name(), parsed.Secrets, vars); err != nil {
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
				Stdout: w, Log: logWriter{"stream " + parsed.Name()}, StopGrace: parsed.StopGrace, Reports: true})
			return notTrusted(err, parsed)
		}, nil
	}
}

func (s *Stream) needsRunning(e *ExternalApp) bool { return s.hasLine(line{e, false}) }

type streamOffer struct {
	name   string
	events streams.Events
	known  bool
}

func (s *Stream) offers(def *streamDefinition) any {
	if def != nil {
		return streamOffer{s.name, def.Events, true}
	}
	return streamOffer{name: s.name}
}
