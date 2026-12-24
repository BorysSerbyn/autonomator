package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

var (
	checkPermission      = sysenv.CheckPermission
	canRequestPermission = sysenv.CanRequestPermission
	askTheOSFor          = sysenv.RequestPermission
	permissionPane       = sysenv.PermissionPane
)

type Permission struct {
	elements
	id      string
	state   atomic.Pointer[permissionState]
	taker   *Hook
	request atomic.Pointer[askedFor]
	g       *graph
	met
}

type askedFor struct {
	at  time.Time
	was permissions.Status
}

func (p *Permission) joined(g *graph)          { p.g = g }
func (p *Permission) Name() string             { return p.id }
func (*Permission) Target() runstatus.Target   { return runstatus.Target{Action: "show-setup"} }
func (p *Permission) Below() []statustree.Node { return []statustree.Node{p.g.permissionSystem()} }

type permissionState struct {
	status    permissions.Status
	checkedAt time.Time
}

func (p *Permission) status() permissions.Status {
	if s := p.state.Load(); s != nil {
		return s.status
	}
	return permissions.NotChecked
}

func (p *Permission) Verdict() statustree.Verdict {
	if !p.status().Blocks() {
		return statustree.Verdict{}
	}
	return statustree.Verdict{Problems: []problem.Problem{{Fix: p.fix(), What: said.T("the " + permissions.Label(p.id) + " permission isn't allowed for " + product.Name), Severity: problem.Error, Setup: true, Blocks: true}}}
}

func (p *Permission) fix() said.Text {
	if where, url := permissionPane(p.id); url == "" {
		return said.T(strings.TrimRight("turn it on for "+product.Name+" "+where, " "))
	}
	return said.T(said.Cmd("permissions", "request", p.id))
}

func (*Permission) called() string             { return "permission" }
func (*Permission) outcome() runstatus.Outcome { return "" }

const permissionKey = "permission:"

func (p *Permission) Key() string { return permissionKey + p.Name() }
func (p *Permission) describe(_ *App, r *DependencyFacts) {
	v := p.view(dependents{})
	r.Permission = &v
}

func (g *graph) permission(name string) *Permission {
	p, _ := known(g, &Permission{id: name})
	return p
}

func (*permissionSystem) Implies() []statustree.Node {
	return permissionsNeeded(permissions.Names()).nodes()
}

type permissionSystem struct {
	leafOfTheApp
	elements
	checker *Hook
	found   atomic.Pointer[permissionsFound]
}

type permissionsFound struct {
	statuses map[string]permissions.Status
	at       time.Time
}

func (g *graph) permissionSystem() *permissionSystem {
	n, _ := known(g, &permissionSystem{})
	return n
}

func (*permissionSystem) Name() string                { return "permissions" }
func (n *permissionSystem) Key() string               { return n.Name() }
func (*permissionSystem) Target() runstatus.Target    { return runstatus.Target{Action: "show-setup"} }
func (*permissionSystem) Verdict() statustree.Verdict { return statustree.JudgesNothing }

func checkPermissions(_ context.Context, a *App, _ dispatch.Due) (ownChange[*permissionSystem], error) {
	started := time.Now()
	statuses, err := checkAll()
	return func(n *permissionSystem) (bool, error) {
		is := &permissionsFound{statuses, started}
		n.found.Store(is)
		return slices.ContainsFunc(permissions.Names(), func(name string) bool { return a.graph.permission(name).learns(is) }), nil
	}, err
}

func (p *Permission) learns(is *permissionsFound) bool {
	r := p.request.Load()
	answered := r != nil && !p.checkedSince(r.at) && !is.at.Before(r.at)
	return answered || p.status() != is.statuses[p.id]
}

func (p *Permission) takeAnswer(_ context.Context, a *App, _ dispatch.Due) (ownChange[*Permission], error) {
	is := a.graph.permissionSystem().found.Load()
	if is == nil || !p.learns(is) {
		return nil, nil
	}
	return func(p *Permission) (bool, error) {
		p.state.Store(&permissionState{is.statuses[p.id], is.at})
		return true, nil
	}, nil
}

func (g *graph) answersToTake() []*Hook {
	var takers []*Hook
	is := g.permissionSystem().found.Load()
	for _, p := range all[*Permission](g) {
		if is != nil && p.learns(is) {
			takers = append(takers, p.taker)
		}
	}
	return takers
}

const followingRequests = "follow permission requests"

func (g *graph) followRequests(j judgements) streams.Lines {
	return func(ctx context.Context, _ string, w io.Writer) error {
		events := streams.NewEmitter(w)
		var emitted time.Time
		for {
			changed := j.changes()
			now := time.Now()
			asked, following := g.followed(now)
			if following && (asked.After(emitted) || now.Sub(emitted) >= followPoll) {
				if err := events.Emit("follow", nil); err != nil {
					return err
				}
				emitted = now
			}
			var poll <-chan time.Time
			if following {
				poll = time.After(followPoll - time.Since(emitted))
			}
			select {
			case <-ctx.Done():
				return nil
			case <-changed:
			case <-poll:
			}
		}
	}
}

func (g *graph) followed(now time.Time) (latest time.Time, following bool) {
	for _, name := range permissions.Names() {
		p := g.permission(name)
		if r := p.request.Load(); r != nil && now.Before(r.at.Add(followFor)) && (p.status() == r.was || p.status() == permissions.NotChecked) {
			latest, following = occurrence.Later(latest, r.at), true
		}
	}
	return latest, following
}

func (p *Permission) checkedSince(t time.Time) bool {
	s := p.state.Load()
	return s != nil && !s.checkedAt.Before(t)
}

var (
	followPoll = 2 * time.Second
	followFor  = 3 * time.Minute
)

func (p *Permission) ask(*App) task {
	r := p.request.Load()
	if r == nil {
		return task{}
	}
	return task{request: r.at.Format(time.RFC3339Nano), do: func(context.Context) error {
		if ok, _ := canRequestPermission(p.id); ok {
			logf("permissions: asking the OS for %s", p.id)
			askTheOSFor(p.id)
		} else {
			logf("permissions: can't ask the OS for %s", p.id)
		}
		return nil
	}}
}

type permissionRequested struct {
	Name string
	At   time.Time
}

func (c *permissionRequested) apply(g *graph) (effect, error) {
	p := g.permission(c.Name)
	p.request.Store(&askedFor{at: c.At, was: p.status()})
	return changed(p), nil
}

func (p *Permission) view(users dependents) PermissionFacts {
	where, url := permissionPane(p.id)
	v := PermissionFacts{Permission: p.id, Label: permissions.Label(p.id), Where: where, SettingsURL: url, Fix: p.fix(), Problems: problem.Reasons(statustree.Reaching(p)), Dependents: users.on(p)}
	v.stated(p.status())
	return v
}

func (v *PermissionFacts) stated(s permissions.Status) {
	v.State, v.Blocks, v.Shown = s, s.Blocks(), s.Shown()
}

const PermissionsProbeEnv = "PA_PERMISSIONS_PROBE"

const probeTimeout = 20 * time.Second

func PrintPermissionsProbe(w io.Writer) error { return json.NewEncoder(w).Encode(checkHere()) }

func checkHere() map[string]permissions.Status {
	found := map[string]permissions.Status{}
	for _, name := range permissions.Names() {
		found[name] = checkPermission(name)
	}
	return found
}

var checkAll = checkInChild

func checkInChild() (map[string]permissions.Status, error) {
	exe, err := os.Executable()
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe)
		cmd.Env = append(os.Environ(), PermissionsProbeEnv+"=1")
		var out []byte
		if out, err = cmd.Output(); err == nil {
			var found map[string]permissions.Status
			if err = json.Unmarshal(out, &found); err == nil && len(found) == len(permissions.Names()) {
				return found, nil
			}
			if err == nil {
				err = fmt.Errorf("it answered for %d permissions, not %d", len(found), len(permissions.Names()))
			}
		}
	}
	return checkHere(), fmt.Errorf("a fresh check failed, so what the daemon itself sees is shown: %w", err)
}

type PermissionRequestFacts struct {
	PermissionFacts
	Asked        bool      `json:"asked"`
	Why          said.Text `json:"why,omitzero"`
	Instructions string    `json:"instructions,omitempty"`
}

func (r *PermissionRequestFacts) instruct() {
	if r.State == permissions.Granted {
		r.Instructions = ""
		return
	}
	verb := "Switch"
	if r.Asked {
		verb = "Answer the prompt, or switch"
	}
	r.Instructions = verb + " on " + product.Name
	if r.Where != "" {
		r.Instructions += " " + r.Where
	}
	r.Instructions += "."
}

type PermissionReportFacts struct {
	CheckedAt   *time.Time        `json:"checkedAt,omitempty"`
	Permissions []PermissionFacts `json:"permissions"`
}

type permissionsAsked struct{ All bool }

func (a *App) PermissionReport(all bool) (PermissionReportFacts, error) {
	return answered[PermissionReportFacts](a, &permissionsAsked{all})
}

func (q *permissionsAsked) answer(_ context.Context, g *graph) (any, error) {
	all := q.All
	out := PermissionReportFacts{Permissions: []PermissionFacts{}}
	if is := g.permissionSystem().found.Load(); is != nil {
		out.CheckedAt = &is.at
	}
	users := g.dependents()
	for _, info := range permissions.All {
		if v := g.permission(info.Name).view(users); all || len(v.Dependents) > 0 {
			out.Permissions = append(out.Permissions, v)
		}
	}
	return out, nil
}

func permissionsNeeded(names []string) Dependencies {
	var ds Dependencies
	for _, name := range names {
		ds.Add(&Permission{id: name}, false)
	}
	return ds
}
