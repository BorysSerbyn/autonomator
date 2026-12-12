package engine

import (
	"errors"
	"fmt"
	"iter"
	"os"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/former"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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
func (w *stream) Dependencies(*App) Dependencies { return programDependencies(w.w.Program) }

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
	return trust.Approval{Stream: tp}, nil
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
	paused(a *App) string
}

type theClock struct{}

func (theClock) replay(l occurrence.Listening, hook string, to time.Time) (iter.Seq[occurrence.Expected], bool) {
	return l.Replay(hook, to), true
}

func (theClock) problems(*App, bool) []problem.Problem { return nil }
func (theClock) paused(*App) string                    { return "" }

type namedStream string

func (namedStream) replay(occurrence.Listening, string, time.Time) (iter.Seq[occurrence.Expected], bool) {
	return nil, false
}

func (w namedStream) paused(a *App) string {
	if found, err := a.FindStream(string(w)); err == nil {
		if on, err := a.Enabled(StreamInstallation(found)); err == nil && !on {
			return "its stream " + string(w) + " is paused"
		}
	}
	return ""
}

type Stream struct{ name string }

func (w Stream) Name() string { return w.name }
func (w Stream) Declarer() DependentView {
	return DependentView{Kind: programs.KindStream, Name: w.name}
}

func (w Stream) Dependencies(a *App) Dependencies {
	if found, err := a.FindStream(w.name); err == nil {
		return programDependencies(found.Program)
	}
	return Dependencies{{SignIn{w.name, programs.KindStream}, false}}
}

type StreamView struct {
	Name        string                `json:"name"`
	Remote      string                `json:"remote,omitempty"`
	RemoteState runstatus.RemoteState `json:"remoteState,omitempty" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Path        string                `json:"path,omitempty"`
	Description string                `json:"description,omitempty"`
	Source      string                `json:"source,omitempty" desc:"Source is its file as written (streams show)."`
	Mode        former.StreamMode     `json:"mode,omitempty" jsonschema:"enum=poll,enum=live" desc:"Mode is poll (run every interval: a discrete stream) or live (one\nlong-lived process that prints events as they happen)."`
	Interval    string                `json:"interval,omitempty" desc:"Interval and Timeout are a poll stream's: how often it runs, and how\nlong one poll may take."`
	Timeout     string                `json:"timeout,omitempty"`
	Program     *ProgramInfo          `json:"program,omitempty" desc:"Program is what runs and with what, which trusting it approves."`
	Enabled     bool                  `json:"enabled" desc:"Enabled is false while it's paused."`
	Trusted     bool                  `json:"trusted"`
	TrustedToo  bool                  `json:"trustedToo,omitempty" desc:"TrustedToo is true, in a hook's review, when trusting the hook trusts\nit too (it's in the hook's Also)."`
	Untrusted   string                `json:"untrusted,omitempty" desc:"Untrusted says why it isn't trusted (no such stream, not trusted yet,\nchanged)."`
	Changes     []string              `json:"changes,omitempty" desc:"Changes since it was last trusted."`
	Hooks       []string              `json:"hooks" desc:"Hooks are the hooks that listen to it; it runs while one of them is\non (and it's trusted and not paused)."`
	LastPollAt  *time.Time            `json:"lastPollAt,omitempty" desc:"LastPollAt is when a poll last worked; StartedAt when a live stream\nlast started; LastEventAt when it last printed a new event."`
	StartedAt   *time.Time            `json:"startedAt,omitempty"`
	LastEventAt *time.Time            `json:"lastEventAt,omitempty"`
	Error       string                `json:"error,omitempty" desc:"Error is why its last poll failed or a live stream last ended early\n(cleared once it works again, or a permission it needs changes), and\nErrorAt when."`
	ErrorAt     *time.Time            `json:"errorAt,omitempty"`
	Permissions []PermissionView      `json:"permissions,omitempty" desc:"Permissions are what the OS must allow it, as its file declares, with\nwhat the scheduler last found: it isn't started while one isn't\ngranted. Absent when none."`
	Apps        []AppView             `json:"apps,omitempty" desc:"Apps are the apps it needs running: while one isn't, the hooks\nlistening to it hear nothing. Absent when none."`
	Held        string                `json:"held,omitempty" desc:"Held says an app it needs is held closed, and by what: it's stopped\nuntil they're done, and that isn't an error (Error is absent meanwhile)."`
	Actions     []string              "json:\"actions,omitempty\" jsonschema:\"enum=turn-on,enum=pause,enum=resume,enum=sign-in,enum=delete\" desc:\"Actions are what this core takes on it now (sign-in: `auth login <name> --kind stream`).\""
	Events      []StreamEvent         `json:"events,omitempty" desc:"Events are the events it declares it prints, in its file's order,\neach with its label and the hooks that act on it. Absent when it\ndeclares none: it may print any type (Hint says so)."`
	Hint        string                `json:"hint,omitempty" desc:"Hint is a nudge about how it's written that doesn't keep it from\nrunning (it doesn't declare its events): never a problem."`
}

func (w Stream) View(a *App) StreamView {
	v := StreamView{Name: w.name, Hooks: []string{}}
	found, err := a.FindStream(w.name)
	if err != nil {
		v.Untrusted = err.Error()
		return v
	}
	x, on := StreamInstallation(found), a.HooksOn()[w.name]
	ns := x.Dependencies(a).walk(a)
	needed, _ := appsIn(ns)
	v.Path, v.Description, v.Mode, v.Program = found.Path, found.Description, former.StreamMode(found.Mode), a.ProgramInfo(found.Program)
	v.Permissions, v.Apps, v.Held, v.Hint = a.permissionViews(x, ns), appViews(a, needed), a.streamHeld(found), StreamHint(found)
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
	for _, h := range on {
		v.Hooks = append(v.Hooks, h.Name)
	}
	if found.Declared() {
		v.Events = StreamEvents(found, on)
	}
	if st := a.StreamStates()[w.name]; st != nil {
		v.LastPollAt, v.StartedAt, v.LastEventAt = st.LastPollAt, st.StartedAt, st.LastEventAt
		if v.Held == "" {
			v.Error, v.ErrorAt = st.Error, st.ErrorAt
		}
	}
	return v
}

func (a *App) HooksOn() map[string][]hooks.Hook {
	out := map[string][]hooks.Hook{}
	if set, err := hooks.In(a.Layout.Hooks()).Load(); err == nil {
		for _, h := range set.Items {
			out[h.On.Stream] = append(out[h.On.Stream], hooks.Hook{Name: h.Name, On: hooks.On{Stream: h.On.Stream, Type: h.On.Type}, Batch: h.Batch})
		}
	}
	return out
}

func (a *App) StreamView(name string) StreamView { return Stream{name}.View(a) }

func (w Stream) Unmet(a *App, off bool) *problem.Problem {
	if off {
		return cantBeOff("is needed")
	}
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
		return &problem.Problem{Text: "isn't trusted (" + why + ")", Untrusted: w.name}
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
	if a.streamHeld(found) != "" {
		return nil
	}
	by := []DependentView{Stream{name}.Declarer()}
	for _, app := range found.Program.Apps {
		if !app.Off && !a.ExternalAppRunning(app.Name) && (ExternalApp{app.Name}).Unmet(a, false) == nil {
			return []problem.Problem{{Text: "its stream " + name + " needs " + app.Name + " running", By: by, Fix: product.Command + " apps open " + app.Name}}
		}
	}
	if ws := a.StreamStates()[name]; failing && ws != nil && ws.Error != "" {
		return []problem.Problem{{Text: "its stream " + name + " is failing: " + ws.Error, By: by}}
	}
	return nil
}

func (a *App) streamHeld(w streams.Stream) string {
	for _, app := range w.Program.Apps {
		if by := a.heldBy(app.Name); !app.Off && len(by) > 0 {
			return heldText(app.Name, by)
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
	return programs.Invocation{Executable: w.Program.Executable, Args: w.Program.Args, Dir: dir, Env: programs.Environment(home, vars),
		StopGrace: w.Program.StopGrace}, nil
}
