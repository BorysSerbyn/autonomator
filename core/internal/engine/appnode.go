package engine

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type appNode struct {
	refused      error
	streamStates atomic.Pointer[map[string]streams.StreamState]
	unsaved      sync.Map
	beside       atomic.Pointer[map[string]string]
	folder       atomic.Pointer[folderReading]
	backend      atomic.Pointer[backendReading]
	usage        atomic.Pointer[usage.Report]
	woke         atomic.Pointer[time.Time]
	spent        atomic.Pointer[[]spend]
	coreNotes
	clock   atomic.Pointer[clock.State]
	streams []streams.Run
	doing   func(stream string) string
}

func (n *appNode) clockState() clock.State {
	if st := n.clock.Load(); st != nil {
		return *st
	}
	return clock.State{}
}

func (g *graph) top() *appNode {
	n, _ := known(g, &appNode{})
	return n
}

type folderReading struct {
	migration error
	leftAsIs  []string
	setAside  []string
	secrets   []problem.Problem
}

const (
	savingState = "what the daemon keeps can't be saved to state.json, so it's lost when the daemon stops: "
)

func (n *appNode) saving(what, why string) {
	if why == "" {
		n.unsaved.Delete(what)
	} else {
		n.unsaved.Store(what, why)
	}
}

type backendReading struct {
	state             llm.State
	settings          []string
	chosen            bool
	err               error
	statusLineMissing bool
}

func readBackend(_ context.Context, a *App) error {
	n := a.graph.top()
	r := backendReading{}
	b, err := a.Backend()
	if err == nil {
		r.state, r.settings = llm.StateOf(b), b.Info().Settings
		r.chosen, err = a.BackendChosen()
	}
	r.err = err
	r.statusLineMissing, err = a.statusLineMissing()
	n.backend.Store(&r)
	return err
}

func (b *backendReading) choose() said.Text {
	t := said.T("choose the backend: `", said.Cmd("settings", "set", "llm.backend", "<backend>"), "`")
	for _, key := range b.settings {
		t = said.T(t, ", `", said.Cmd("settings", "set", key, "<value>"), "`")
	}
	return t
}

func (n *appNode) spending() []spend {
	if held := n.spent.Load(); held != nil {
		return *held
	}
	return nil
}

func (n *appNode) spend(s spend) { n.setSpent(append(slices.Clone(n.spending()), s)) }

func (n *appNode) setSpent(runs []spend) {
	from := time.Now().Add(-usage.Week)
	runs = slices.DeleteFunc(runs, func(s spend) bool { return s.StartedAt.Before(from) })
	n.spent.Store(&runs)
}

type spend struct {
	usage.Run
	Backend string `json:"backend"`
}

func (*appNode) Name() string             { return "" }
func (*appNode) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (*appNode) Below() []statustree.Node { return nil }
func (*appNode) Kind() runstatus.Kind     { return runstatus.KindCore }
func (*appNode) Notifies() bool           { return false }

func (n *appNode) Problems() []problem.Problem {
	var out []problem.Problem
	add := func(what, fix said.Text, severity problem.Severity, setup bool) {
		p := problem.Problem{What: what, Fix: fix, Severity: severity, Setup: setup}
		if setup {
			p.Opens = runstatus.Target{Action: "show-setup"}
		}
		out = append(out, p)
	}
	if n.refused != nil {
		add(said.TextOf(n.refused), said.T("run the version that converted it, or a later one (`", said.Cmd("update"), "` installs the latest release)"), problem.Error, false)
	}
	b := n.backend.Load()
	switch {
	case b == nil:
	case b.err != nil:
		add(said.TextOf(b.err), said.Text{}, problem.Error, true)
	case !b.state.Problem.IsZero():
		fix := b.choose()
		if b.state.SignIn != "" {
			fix = said.T("sign in: `", said.Cmd("auth", "login", b.state.SignIn), "`; or ", fix)
		}
		add(b.state.Status(), fix, problem.Error, true)
	case !b.chosen:
		add(said.T("no model backend is chosen yet: prompts run with the default, "+b.state.Name), b.choose(), problem.Attention, true)
	}
	if f := n.folder.Load(); f != nil {
		if f.migration != nil {
			add(said.T("the data folder can't be converted: "+f.migration.Error()), said.T("fix what it says: the next command tries again"), problem.Error, true)
		}
		for _, left := range f.leftAsIs {
			add(said.T("left as it was when converting what an earlier version left: "+left), said.T("fix what it says: the next command tries again"), problem.Error, true)
		}
		for _, p := range f.secrets {
			add(p.What, p.Fix, problem.Error, false)
		}
		for _, kept := range f.setAside {
			add(said.T(kept), said.T("repair it and put it back while the daemon is stopped, or delete it"), problem.Error, false)
		}
	}
	var unsaved []string
	n.unsaved.Range(func(what, why any) bool {
		unsaved = append(unsaved, what.(string)+why.(string))
		return true
	})
	slices.Sort(unsaved)
	for _, what := range unsaved {
		add(said.T(what), said.Text{}, problem.Error, false)
	}
	if u := n.usage.Load(); u != nil && u.CantRead && b != nil && b.statusLineMissing {
		add(said.T("the plan's usage can't be read: "+u.ReadError), said.T("read it from the Claude Code status line instead: `", said.Cmd("usage", "statusline", "install"), "`"), problem.Error, true)
	}
	if u := n.usage.Load(); u != nil && u.Over {
		add(said.T("scheduled runs don't start: "+u.Reason), said.T(u.Fix), problem.Attention, false)
	}
	read := n.streamsRead()
	for _, name := range slices.Sorted(maps.Keys(read)) {
		if failing := read[name].Failing(); !failing.IsZero() && n.doing != nil {
			add(said.T("can't "+n.doing(name)+": ", failing), said.Text{}, problem.Error, false)
		}
	}
	if beside := n.beside.Load(); beside != nil {
		for _, doing := range slices.Sorted(maps.Keys(*beside)) {
			add(said.T("can't "+doing+": "+(*beside)[doing]), said.T("fix what it says, then restart the daemon: `", said.Cmd("login-items", "stop"), "`, then `", said.Cmd("login-items", "start"), "`"), problem.Error, false)
		}
	}
	if waiting := len(n.read().Waiting()); waiting > 0 {
		what := "1 notification waits for me to acknowledge it"
		if waiting > 1 {
			what = strconv.Itoa(waiting) + " notifications wait for me to acknowledge them"
		}
		out = append(out, problem.Problem{What: said.T(what), Fix: said.T(said.Cmd("notifications", "list", "--waiting")),
			Severity: problem.Attention, Opens: runstatus.Target{Action: "show-notifications"}})
	}
	return out
}

type coreNotes struct {
	notes atomic.Pointer[notifications.File]
}

type savedApp struct {
	Notifications notifications.File             `json:"notifications,omitzero"`
	Clock         clock.State                    `json:"clock,omitzero"`
	Spent         []spend                        `json:"spent,omitempty"`
	Streams       map[string]streams.StreamState `json:"streams,omitempty"`
}

func (n *appNode) streamsRead() map[string]streams.StreamState {
	if read := n.streamStates.Load(); read != nil {
		return *read
	}
	return nil
}

func (n *appNode) saved() any {
	v := savedApp{Clock: n.clockState(), Spent: n.spending(), Streams: n.streamsRead()}
	if f := n.notes.Load(); f != nil && len(f.Notifications) > 0 {
		v.Notifications = *f
	}
	if len(v.Notifications.Notifications) == 0 && v.Clock == (clock.State{}) && len(v.Spent) == 0 && len(v.Streams) == 0 {
		return nil
	}
	return v
}

func (n *appNode) restore(s atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedApp](s, key)
	n.notes.Store(&v.Notifications)
	n.clock.Store(&v.Clock)
	n.spent.Store(&v.Spent)
	n.streamStates.Store(&v.Streams)
	return err
}

func (n *coreNotes) read() *notifications.File {
	if notes := n.notes.Load(); notes != nil {
		return notes
	}
	return &notifications.File{}
}

func (n *coreNotes) own() *notifications.File {
	return &notifications.File{Notifications: slices.Clone(n.read().Notifications)}
}

func (n *coreNotes) change(change func(f *notifications.File) error) error {
	f := n.own()
	if err := change(f); err != nil {
		return err
	}
	n.notes.Store(f)
	return nil
}
