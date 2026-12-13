package engine

import (
	"fmt"
	"iter"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type stream struct{ parsed streams.Stream }

func (x *stream) Name() string        { return x.parsed.Name }
func (x *stream) Path() string        { return x.parsed.Path }
func (x *stream) Description() string { return x.parsed.Description }
func (x *stream) Source() string      { return x.parsed.Source }
func (x *stream) Settings() []settings.Setting {
	return settings.StreamSettings(Streams.Key(x.parsed.Name, ""))
}
func (x *stream) Store() Store                   { return Streams }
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

var streamFiles = []string{streams.DescriptionFile}

type streamStore struct{ place }

func (s *streamStore) load(l Layout) ([]Installation, []Broken, error) {
	set, err := streams.In(l.Streams()).Load()
	return folderLoad(set, err, func(parsed streams.Stream) Installation { return &stream{parsed: parsed} })
}

func (s *streamStore) add(a *App, name, from string, replace bool) (string, error) {
	added, err := a.AddStream(name, from, replace)
	return added.Path, err
}

func (s *streamStore) remove(l Layout, name string) (string, error) {
	return streams.In(l.Streams()).Delete(name)
}

func (s *streamStore) data(l Layout, name string) string { return l.StreamData(name) }

func (s *streamStore) installed(id, name, path string) string {
	return fmt.Sprintf("Installed %s as the stream %q (%s), not trusted: it runs once trusted, while a "+vocabulary.ClockNoun+" that's on listens to it.\n"+
		"Trusting a "+vocabulary.EventNoun+" that listens to it trusts it too ("+product.Command+" "+vocabulary.Tree+" trust <"+vocabulary.EventNoun+"> --resume)", id, name, path)
}

func (s *streamStore) Read(t *templates.Template, path, text string) error {
	parsed, err := streams.Parse(t.Name, text)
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
	problems(a *App) (stopping, failing []problem.Problem)
	paused(a *App) string
}

type theClock struct{}

func (theClock) replay(l occurrence.Listening, hook string, to time.Time) (iter.Seq[occurrence.Expected], bool) {
	return l.Replay(hook, to), true
}

func (theClock) problems(*App) (stopping, failing []problem.Problem) { return nil, nil }
func (theClock) paused(*App) string                                  { return "" }

type Stream struct{ name string }

func (s Stream) Name() string  { return s.name }
func (s Stream) Named() string { return "its stream " + s.name }

func (s Stream) untrusted(a *App) string {
	x, p := a.loaded(Streams, s.name)
	if p != nil {
		return ""
	}
	why, _ := a.notTrusted(x)
	return why
}

func (Stream) called() string { return "stream" }

func (Stream) replay(occurrence.Listening, string, time.Time) (iter.Seq[occurrence.Expected], bool) {
	return nil, false
}

func (s Stream) paused(a *App) string {
	if found, err := a.FindStream(s.name); err == nil {
		if on, err := a.Enabled(StreamInstallation(found)); err == nil && !on {
			return s.Named() + " is paused"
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

func (s Stream) View(a *App) StreamView { return s.view(a, a.dependents()) }

func (s Stream) view(a *App, users dependents) StreamView {
	v := StreamView{Name: s.name, Dependents: users.on(s)}
	x, p := a.loaded(Streams, s.name)
	if p != nil {
		v.Problem, v.Fix = "it "+p.What, p.Fix
		v.stand()
		streamWords(&v)
		return v
	}
	found := x.(*stream).parsed
	v.Path, v.Description, v.Mode, v.Program = found.Path, found.Description, found.Mode, programView(a, Streams, found.Program)
	nodes := x.Dependencies(a).walk(a)
	untrusted := untrustedIn(a, nodes)
	v.Dependencies, v.Hint = a.dependencyRows(nodes, untrusted), StreamHint(found)
	wordRows(v.Dependencies, s.name)
	v.Held = heldIn(v.Dependencies)
	if found.Mode == streams.ModePoll {
		v.Interval, v.Timeout = settings.DurationText(found.Interval), settings.DurationText(found.Timeout)
	}
	v.Enabled, _ = a.Enabled(x)
	rv, err := a.Review(x)
	v.Changes = rv.Changes
	switch why, p := rv.state(x, err); {
	case why != "":
		v.Untrusted = why
	case p != nil:
		v.Problem, v.Fix = "it "+p.What, p.Fix
	case len(untrusted) > 0:
		v.Untrusted = untrusted[0].Text()
	default:
		v.Trusted = true
	}
	if st := a.StreamStates()[s.name]; st != nil {
		v.LastPollAt, v.StartedAt, v.LastEventAt = st.LastPollAt, st.StartedAt, st.LastEventAt
		if v.Held == "" {
			v.Error, v.ErrorAt = st.Error, st.ErrorAt
		}
	}
	if found.Declared() {
		v.Events = a.streamEvents(found)
	}
	v.stand()
	v.Actions.toggle(Streams.Name(), s.name, !v.Trusted, v.Enabled, v.Trusted)
	streamWords(&v)
	if v.Program != nil && len(v.Program.Secrets) > 0 {
		v.Actions.add("sign-in", "auth", "login", s.name)
	}
	v.Actions.add("edit", Streams.Name(), "update", s.name)
	v.Actions.deletes(Streams.Name(), s.name, streamDeleteText)
	return v
}

func (s Stream) describe(a *App, r *DependencyRow) {
	v := s.view(a, dependents{})
	v.Dependencies = nil
	r.Stream = &v
}

func (Stream) outcome() runstatus.Outcome { return "" }

func heldIn(rows []DependencyRow) string {
	for _, r := range rows {
		if r.App != nil && !r.Off && len(r.App.HeldBy) > 0 {
			return heldText(r.Name, r.App.HeldBy)
		}
	}
	return ""
}

func (a *App) StreamViews(names []string) ([]StreamView, error) {
	users := a.dependents()
	out := make([]StreamView, len(names))
	for i, name := range names {
		out[i] = Stream{name}.view(a, users)
	}
	return out, users.err
}

func (a *App) StreamView(name string) StreamView { return Stream{name}.View(a) }

func (s Stream) Unmet(a *App, _ bool) *problem.Problem {
	x, p := a.loaded(Streams, s.name)
	if p != nil {
		return p
	}
	if _, p := a.notTrusted(x); p != nil {
		return p
	}
	if why := s.paused(a); why != "" {
		return &problem.Problem{What: "is paused", Fix: product.Command + " streams resume " + s.name}
	}
	return nil
}

func (s Stream) problems(a *App) (stopping, failing []problem.Problem) {
	found, err := a.FindStream(s.name)
	if err != nil {
		return nil, nil
	}
	rows := a.dependencyRows(StreamInstallation(found).Dependencies(a).walk(a), nil)
	if heldIn(rows) != "" {
		return nil, nil
	}
	by := []problem.Named{s}
	for _, r := range rows {
		if r.App != nil && !r.Off && !r.App.Running && r.App.Problem == "" {
			return []problem.Problem{{What: "needs " + r.Name + " running", About: s, By: by, Fix: product.Command + " apps open " + r.Name}}, nil
		}
	}
	if state := a.StreamStates()[s.name]; state != nil && state.Error != "" {
		return nil, []problem.Problem{{What: "is failing: " + state.Error, About: s, By: by}}
	}
	return nil, nil
}

func (a *App) streamHeld(parsed streams.Stream) string {
	return heldIn(a.dependencyRows(StreamInstallation(parsed).Dependencies(a).walk(a), nil))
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
	if err := a.secretNameFree(Streams, name, parsed.Program.Secrets); err != nil {
		return streams.Stream{}, err
	}
	return add(a, Streams, name, nil, replace, func() (streams.Stream, error) { return streams.In(a.Layout.Streams()).Add(name, from, replace) })
}

func (a *App) streamEvents(parsed streams.Stream) []StreamEvent {
	set, _ := Hooks.Files(a.Layout).Load()
	out := make([]StreamEvent, 0, len(parsed.Events))
	for _, e := range parsed.Events {
		ev := StreamEvent{Type: e.Type, Label: e.Label, Hooks: []string{}}
		for _, r := range set.Items {
			if r.On != nil && r.On.Stream == parsed.Name && r.On.Matches(e.Type) {
				ev.Hooks = append(ev.Hooks, r.Name)
			}
		}
		out = append(out, ev)
	}
	return out
}

func StreamHint(parsed streams.Stream) string {
	if parsed.Declared() {
		return ""
	}
	return "it doesn't declare the events it prints: list them under events in its " + streams.DescriptionFile +
		" (like key.end: End key pressed), so " + vocabulary.ClockNouns + " pick from them and say what each means"
}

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

func (a *App) TrustWith(approvals map[string]trust.Approval) error {
	if len(approvals) == 0 {
		return nil
	}
	defer a.forgetInstalls()
	return a.trustStore().Trust(approvals, time.Now())
}

func (a *App) StreamStates() map[string]*streams.StreamState {
	st, err := streams.LoadState(a.Layout.StreamState())
	if err != nil {
		return nil
	}
	return st.Streams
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
		return programs.Invocation{}, fmt.Errorf("its executable isn't the one you trusted: review it with `%s streams trust %s`", product.Command, parsed.Name)
	}
	vars := map[string]string{}
	if err := a.secretEnv(Streams, parsed.Name, parsed.Program.Secrets, vars); err != nil {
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
	return programs.Invocation{Executable: parsed.Program.Executable, Args: parsed.Program.Args, Dir: dir, Env: programs.Environment(home, vars),
		StopGrace: parsed.Program.StopGrace}, nil
}

func (v *StreamView) stand() {
	switch {
	case v.Mode == streams.ModePoll:
		v.ModeText = "Polls every " + v.Interval
	case v.Mode != "":
		v.ModeText = "Runs live"
	}
	if v.Hint != "" {
		v.Hint = words.Capitalize(v.Hint) + "."
	}
	v.WontRun = wontRun(v.Dependencies)
	switch {
	case v.Problem != "":
		v.State, v.Health, v.Summary = "broken", runstatus.HealthError, words.Capitalize(v.Problem)
	case !v.Trusted:
		v.State, v.Health, v.Summary = "untrusted", runstatus.HealthAttention, "Not trusted ("+v.Untrusted+")"
	case !v.Enabled:
		v.State, v.Health, v.Summary = "paused", runstatus.HealthNone, "Paused"
	case v.Held != "":
		v.State, v.Health, v.Summary = "held", runstatus.HealthNone, "Stopped: "+v.Held
	case v.Error != "":
		v.State, v.Health, v.Summary = "failing", runstatus.HealthError, "Failing: "+v.Error
	default:
		v.State, v.Health, v.Summary = "ok", runstatus.HealthOK, v.ModeText
	}
}

func streamWords(v *StreamView) {
	v.FileTitle, v.HooksTitle, v.TrustNote = streamFileTitle, streamHooksTitle, streamTrustNote
	v.ReadOnlyNote = "Read-only: the app's copy. Update it from a terminal (`" + product.Command + " streams update " + v.Name + " --from <folder>/" + streams.DescriptionFile + "`)."
	names := make([]string, 0, len(v.Dependents))
	for _, d := range v.Dependents {
		names = append(names, d.Name)
	}
	v.ListText, v.HooksText = streamListeners(names)
	for i, e := range v.Events {
		v.Events[i].HooksText = eventListeners(e.Hooks)
	}
	for i, ac := range v.Actions {
		v.Actions[i].Help = streamHelps[ac.Name]
	}
}
