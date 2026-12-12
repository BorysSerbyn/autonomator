package engine

import (
	"errors"
	"fmt"
	"iter"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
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
	return settings.StreamSettings(Streams.Key(x.parsed.Name, ""))
}
func (x *stream) Store() Store                   { return Streams }
func (x *stream) secrets() []programs.Secret     { return x.parsed.Program.Secrets }
func (x *stream) Dependencies(*App) Dependencies { return programDependencies(x.parsed.Program) }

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
	return fmt.Sprintf("Installed %s as the stream %q (%s), not trusted: it runs once trusted, while a routine that's on listens to it.\n"+
		"Trusting a routine that listens to it trusts it too ("+product.Command+" routines trust <routine> --resume)", id, name, path)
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
	t.Apps, t.Executables = templates.AppNames(parsed.Program), []string{programs.ExecutableBeside(path, text)}
	return nil
}

func StreamInstallation(parsed streams.Stream) Installation { return &stream{parsed: parsed} }

type eventStream interface {
	replay(l occurrence.Listening, routine string, to time.Time) (iter.Seq[occurrence.Expected], bool)
	problems(a *App) (stopping, failing []problem.Problem)
	paused(a *App) string
}

type theClock struct{}

func (theClock) replay(l occurrence.Listening, routine string, to time.Time) (iter.Seq[occurrence.Expected], bool) {
	return l.Replay(routine, to), true
}

func (theClock) problems(*App) (stopping, failing []problem.Problem) { return nil, nil }
func (theClock) paused(*App) string                                  { return "" }

type Stream struct{ name string }

func (s Stream) Name() string  { return s.name }
func (s Stream) Named() string { return "its stream " + s.name }

func (s Stream) untrusted(a *App) (string, error) {
	found, err := a.FindStream(s.name)
	if err != nil {
		return "", nil
	}
	return a.StreamUntrusted(found)
}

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

type StreamView struct {
	Name        string                `json:"name"`
	Remote      string                `json:"remote,omitempty"`
	RemoteState runstatus.RemoteState `json:"remoteState,omitempty" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Path        string                `json:"path,omitempty"`
	Description string                `json:"description,omitempty"`
	Source      string                `json:"source,omitempty" desc:"Source is its file as written (streams show)."`
	Mode        string                `json:"mode,omitempty" jsonschema:"enum=poll,enum=live" desc:"Mode is poll (run every interval: a discrete stream) or live (one\nlong-lived process that prints events as they happen)."`
	Interval    string                `json:"interval,omitempty" desc:"Interval and Timeout are a poll stream's: how often it runs, and how\nlong one poll may take."`
	Timeout     string                `json:"timeout,omitempty"`
	Program     *ProgramView          `json:"program,omitempty" desc:"Program is what runs and with what, which trusting it approves."`
	Enabled     bool                  `json:"enabled" desc:"Enabled is false while it's paused."`
	Trusted     bool                  `json:"trusted"`
	TrustedToo  bool                  `json:"trustedToo,omitempty" desc:"TrustedToo is true, in a routine's review, when trusting the routine\ntrusts it too."`
	Untrusted   string                `json:"untrusted,omitempty" desc:"Untrusted says why it isn't trusted (no such stream, not trusted yet,\nchanged)."`
	Changes     []string              `json:"changes,omitempty" desc:"Changes since it was last trusted."`
	Routines    []string              `json:"routines" desc:"Routines are the routines that listen to it; it runs while one of\nthem is on (and it's trusted and not paused)."`
	LastPollAt  *time.Time            `json:"lastPollAt,omitempty" desc:"LastPollAt is when a poll last worked; StartedAt when a live stream\nlast started; LastEventAt when it last printed a new event."`
	StartedAt   *time.Time            `json:"startedAt,omitempty"`
	LastEventAt *time.Time            `json:"lastEventAt,omitempty"`
	Error       string                `json:"error,omitempty" desc:"Error is why its last poll failed or a live stream last ended early\n(cleared once it works again, or a permission it needs changes), and\nErrorAt when."`
	ErrorAt     *time.Time            `json:"errorAt,omitempty"`
	DependenciesView
	Held    string        `json:"held,omitempty" desc:"Held says an app it needs is held closed, and by what: it's stopped\nuntil they're done, and that isn't an error (Error is absent meanwhile)."`
	Actions Actions       `json:"actions,omitempty" desc:"Actions are what can be done to it now, each with its command (review,\nturn-on while it isn't trusted, pause or resume, sign-in, delete)."`
	Events  []StreamEvent `json:"events,omitempty" desc:"Events are the events it declares it prints, in its file's order,\neach with its label and the routines that act on it. Absent when it\ndeclares none: it may print any type (Hint says so)."`
	Hint    string        `json:"hint,omitempty" desc:"Hint is a nudge about how it's written that doesn't keep it from\nrunning (it doesn't declare its events): never a problem."`
}

func (s Stream) View(a *App) StreamView {
	v := StreamView{Name: s.name, Routines: []string{}}
	found, err := a.FindStream(s.name)
	if err != nil {
		v.Untrusted = err.Error()
		return v
	}
	x := StreamInstallation(found)
	v.Path, v.Description, v.Mode, v.Program = found.Path, found.Description, found.Mode, a.ProgramView(Streams, found.Program)
	v.DependenciesView, v.Hint = a.dependenciesView(x.Dependencies(a).walk(a)), StreamHint(found)
	v.Held = v.held()
	if found.Mode == streams.ModePoll {
		v.Interval, v.Timeout = settings.DurationText(found.Interval), settings.DurationText(found.Timeout)
	}
	v.Enabled, _ = a.Enabled(x)
	switch rv, err := a.Review(x); {
	case err != nil:
		v.Untrusted = err.Error()
	case !rv.Known:
		v.Untrusted = "not trusted yet"
	case !rv.Trusted:
		v.Untrusted, v.Changes = "changed since you trusted it: "+strings.Join(rv.Changes, "; "), rv.Changes
	default:
		v.Trusted, v.Changes = true, rv.Changes
	}
	if st := a.StreamStates()[s.name]; st != nil {
		v.LastPollAt, v.StartedAt, v.LastEventAt = st.LastPollAt, st.StartedAt, st.LastEventAt
		if v.Held == "" {
			v.Error, v.ErrorAt = st.Error, st.ErrorAt
		}
	}
	v.Actions.toggle(Streams.Name(), s.name, !v.Trusted, v.Enabled, v.Trusted)
	if v.Program != nil && len(v.Program.Secrets) > 0 {
		v.Actions.add("sign-in", "auth", "login", s.name)
	}
	v.Actions.add("delete", Streams.Name(), "delete", s.name)
	return v
}

func (v DependenciesView) held() string {
	for _, app := range v.Apps {
		if !app.Off && len(app.HeldBy) > 0 {
			return heldText(app.Name, app.HeldBy)
		}
	}
	return ""
}

func (a *App) StreamViews(names []string) ([]StreamView, error) {
	users, err := a.dependents()
	out := make([]StreamView, len(names))
	for i, name := range names {
		out[i] = Stream{name}.View(a)
		if listening := users.of(Stream{name}, false); listening != nil {
			out[i].Routines = listening
		}
		if found, err := a.FindStream(name); err == nil && found.Declared() {
			out[i].Events = a.streamEvents(found, out[i].Routines)
		}
	}
	return out, err
}

func (a *App) StreamView(name string) StreamView {
	vs, _ := a.StreamViews([]string{name})
	return vs[0]
}

func (s Stream) Unmet(a *App, _ bool) *problem.Problem {
	found, err := a.FindStream(s.name)
	var broken Broken
	switch {
	case err == nil:
	case !Streams.Exists(a.Layout, s.name):
		return &problem.Problem{What: "isn't installed", Fix: product.Command + " streams add " + s.name + " --from <folder>/" + streams.DescriptionFile}
	case errors.As(err, &broken):
		return &problem.Problem{What: fmt.Sprintf("doesn't load: %v", broken.Err)}
	default:
		return &problem.Problem{What: err.Error()}
	}
	switch why, err := a.StreamUntrusted(found); {
	case err != nil:
		return &problem.Problem{What: err.Error()}
	case why != "":
		return &problem.Problem{What: "isn't trusted (" + why + ")"}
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
	v := a.dependenciesView(StreamInstallation(found).Dependencies(a).walk(a))
	if v.held() != "" {
		return nil, nil
	}
	by := []problem.Named{s}
	for _, app := range v.Apps {
		if !app.Off && !app.Running && app.Problem == "" {
			return []problem.Problem{{What: "needs " + app.Name + " running", About: s, By: by, Fix: product.Command + " apps open " + app.Name}}, nil
		}
	}
	if state := a.StreamStates()[s.name]; state != nil && state.Error != "" {
		return nil, []problem.Problem{{What: "is failing: " + state.Error, About: s, By: by}}
	}
	return nil, nil
}

func (a *App) streamHeld(parsed streams.Stream) string {
	return a.dependenciesView(StreamInstallation(parsed).Dependencies(a).walk(a)).held()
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

type StreamEvent struct {
	Type     string   `json:"type"`
	Label    string   `json:"label" desc:"Label is what it means, in words (\"End key pressed\")."`
	Routines []string `json:"routines" desc:"Routines are the routines that act on it: those listening for its type,\nand those listening for every type."`
}

func (a *App) streamEvents(parsed streams.Stream, listening []string) []StreamEvent {
	set, _ := routines.In(a.Layout.Routines()).Load()
	out := make([]StreamEvent, 0, len(parsed.Events))
	for _, e := range parsed.Events {
		ev := StreamEvent{Type: e.Type, Label: e.Label, Routines: []string{}}
		for _, r := range set.Items {
			if slices.Contains(listening, r.Name) && r.On != nil && r.On.Matches(e.Type) {
				ev.Routines = append(ev.Routines, r.Name)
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
		" (like key.end: End key pressed), so routines pick from them and say what each means"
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

func (a *App) StreamUntrusted(parsed streams.Stream) (string, error) {
	why, _, err := a.untrusted(StreamInstallation(parsed), "changed since you trusted it: %s")
	return why, err
}

func (a *App) TrustWith(approvals map[string]trust.Approval) error {
	if len(approvals) == 0 {
		return nil
	}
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
