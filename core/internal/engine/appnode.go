package engine

import (
	"context"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type appNode struct {
	daemon  atomic.Pointer[daemonReading]
	folder  atomic.Pointer[folderReading]
	backend atomic.Pointer[backendReading]
	usage   atomic.Pointer[usage.Report]
	release atomic.Pointer[update.Reading]
	woke    atomic.Pointer[time.Time]
	spent   atomic.Pointer[[]spend]
	coreNotes
	below               []Node
	owned               []hookOwner
	checkingPermissions *Hook
	readingLoginPath    *Hook
	readingRuns         *Hook
	streams             []streams.Run
}

func (g *graph) top() *appNode { return g.hold(appKey, func() Node { return &appNode{} }).(*appNode) }

type daemonReading struct {
	problem        said.Text
	streamsFailing []said.Text
}

type folderReading struct {
	migration error
	leftAsIs  []string
	secrets   []problem.Problem
}

type backendReading struct {
	state       llm.State
	settings    []string
	chosen      bool
	err         error
	usageWhy    string
	usageUnread bool
}

func readBackend(_ context.Context, a *App, n Node) error {
	r := backendReading{}
	b, err := a.Backend()
	if err == nil {
		r.state, r.settings = llm.StateOf(b), b.Info().Settings
		r.chosen, err = a.BackendChosen()
	}
	r.err = err
	why, installed, ok, err := a.planUsageUnread()
	if ok && !installed {
		r.usageWhy, r.usageUnread = why, true
	}
	n.(*appNode).backend.Store(&r)
	return err
}

func (b *backendReading) choose() said.Text {
	t := said.T("choose the backend: `", said.Cmd("settings", "set", "llm.backend", "<backend>"), "`")
	for _, key := range b.settings {
		t = said.T(t, ", `", said.Cmd("settings", "set", key, "<value>"), "`")
	}
	return t
}

type spend struct {
	usage.Run
	Backend string
}

func (*appNode) Name() string             { return "" }
func (*appNode) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (n *appNode) Below() []Node          { return n.below }
func (*appNode) Key() string              { return appKey }

func (n *appNode) Problems() []problem.Problem {
	var out []problem.Problem
	add := func(what, fix said.Text, severity problem.Severity, setup bool) {
		p := problem.Problem{What: what, Fix: fix, Severity: severity, Setup: setup}
		if setup {
			p.Opens = runstatus.Target{Action: "show-setup"}
		}
		out = append(out, p)
	}
	d := n.daemon.Load()
	if d != nil && !d.problem.IsZero() {
		add(said.T("the daemon can't work: ", d.problem), said.Text{}, problem.Error, false)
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
	}
	if b != nil && b.usageUnread {
		add(said.T("the plan's usage can't be read: "+b.usageWhy), said.T("read it from the Claude Code status line instead: `", said.Cmd("usage", "statusline", "install"), "`"), problem.Error, true)
	}
	if u := n.usage.Load(); u != nil && u.Over {
		add(said.T("scheduled runs don't start: "+u.Reason), said.T(u.Fix), problem.Attention, false)
	}
	if d != nil {
		for _, failing := range d.streamsFailing {
			add(failing, said.Text{}, problem.Error, false)
		}
	}
	for _, w := range waitingIn(n.read()) {
		out = append(out, problem.Problem{What: said.T(w.Title + " waits for me to acknowledge it"), Fix: said.T(said.Cmd("notifications", "ack", w.ID)),
			Severity: problem.Attention, Opens: runstatus.Target{Action: "show-notifications"}})
	}
	return out
}

const appKey = "core"

type coreNotes struct {
	notes atomic.Pointer[notifications.File]
}

type savedApp struct {
	Notifications notifications.File `json:"notifications,omitzero"`
}

func (n *coreNotes) saved() any {
	if f := n.notes.Load(); f != nil && len(f.Notifications) > 0 {
		return savedApp{Notifications: *f}
	}
	return nil
}

func (n *coreNotes) restore(s atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedApp](s, key)
	n.notes.Store(&v.Notifications)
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

func waitingIn(f *notifications.File) []runstatus.Waiting {
	out := []runstatus.Waiting{}
	for _, n := range f.Waiting() {
		out = append(out, runstatus.Waiting{ID: n.ID, Title: n.Title})
	}
	return out
}
