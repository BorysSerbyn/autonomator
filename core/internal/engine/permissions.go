package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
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
	id      string
	state   atomic.Pointer[permissionState]
	request atomic.Pointer[permissionRequest]
	asker   *Actuator
	met
}

type permissionRequest struct {
	at, asked time.Time
	was       permissions.Status
}

func (r *permissionRequest) answered(p *Permission) bool {
	return !r.asked.IsZero() && p.checkedSince(r.asked)
}

func (p *Permission) Name() string             { return p.id }
func (*Permission) Target() runstatus.Target   { return runstatus.Target{Action: "show-setup"} }
func (p *Permission) Below() []statustree.Node { return brought(p.asker) }

func (p *Permission) bring(g *graph) {
	p.asker = g.actuator("ask for the "+p.id+" permission", byHandOnly, said.Text{}, func(context.Context, dispatch.Due) error {
		p.ask()
		return nil
	})
}

func (p *Permission) components() []hookOwner { return []hookOwner{p.asker} }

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

func (p *Permission) Problems() []problem.Problem {
	if !p.status().Blocks() {
		return nil
	}
	return []problem.Problem{{Fix: p.fix(), What: said.T("the " + permissions.Label(p.id) + " permission isn't allowed for " + product.Name), Severity: problem.Error, Setup: true, Blocks: true}}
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

func (g *graph) holdPermissions(definitions) {
	for _, name := range permissions.Names() {
		g.hold(&Permission{id: name})
	}
}

func checkPermissions(context.Context, *App, dispatch.Due) ([]Mutation, error) {
	started := time.Now()
	return []Mutation{&permissionsChecked{Found: checkAll(), At: started}}, nil
}

const followingRequests = "follow permission requests"

func (g *graph) followRequests(changes func() <-chan struct{}) streams.Lines {
	return func(ctx context.Context, _ string, w io.Writer) error {
		events := streams.NewEmitter(w)
		var emitted time.Time
		for {
			changed := changes()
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
		if r := p.request.Load(); r != nil && !r.asked.IsZero() && now.Before(r.asked.Add(followFor)) && (p.status() == r.was || p.status() == permissions.NotChecked) {
			latest, following = occurrence.Later(latest, r.asked), true
		}
	}
	return latest, following
}

type permissionsChecked struct {
	Found map[string]permissions.Status
	At    time.Time
}

func (c *permissionsChecked) changed(g *graph) []statustree.Node {
	var out []statustree.Node
	for _, name := range permissions.Names() {
		out = append(out, g.permission(name))
	}
	return out
}

func (c *permissionsChecked) unchanged(g *graph) bool {
	for _, name := range permissions.Names() {
		p := g.permission(name)
		if p.status() != c.Found[name] {
			return false
		}
		if r := p.request.Load(); r != nil && !r.asked.IsZero() && !r.answered(p) && !c.At.Before(r.asked) {
			return false
		}
	}
	return true
}

func (c *permissionsChecked) apply(g *graph) error {
	for _, name := range permissions.Names() {
		g.permission(name).state.Store(&permissionState{c.Found[name], c.At})
	}
	return nil
}

func (p *Permission) checkedSince(t time.Time) bool {
	s := p.state.Load()
	return s != nil && !s.checkedAt.Before(t)
}

var (
	followPoll = 2 * time.Second
	followFor  = 3 * time.Minute
)

func (p *Permission) ask() {
	if r := p.request.Load(); r == nil || !r.asked.IsZero() {
		return
	}
	if ok, _ := canRequestPermission(p.id); ok {
		logf("permissions: asking the OS for %s", p.id)
		askTheOSFor(p.id)
	} else {
		logf("permissions: can't ask the OS for %s", p.id)
	}
}

type permissionRequested struct {
	Name string
	At   time.Time
}

func (c *permissionRequested) apply(g *graph) error {
	p := g.permission(c.Name)
	p.request.Store(&permissionRequest{at: c.At, was: p.status()})
	return nil
}

func (c *permissionRequested) changed(g *graph) []statustree.Node {
	return []statustree.Node{g.permission(c.Name)}
}

type permissionAsked struct {
	Name    string
	For, At time.Time
}

func (c *permissionAsked) apply(g *graph) error {
	p := g.permission(c.Name)
	if r := p.request.Load(); r != nil && r.at.Equal(c.For) {
		asked := *r
		asked.asked = c.At
		p.request.Store(&asked)
	}
	return nil
}

func (c *permissionAsked) changed(g *graph) []statustree.Node {
	return []statustree.Node{g.permission(c.Name)}
}

func (p *Permission) view(users dependents) PermissionFacts {
	where, url := permissionPane(p.id)
	v := PermissionFacts{Permission: p.id, Label: permissions.Label(p.id), Where: where, SettingsURL: url, Fix: p.fix(), Problems: problem.Reasons(statustree.ProblemsBelow(p)), Dependents: users.on(p)}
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

func checkInChild() map[string]permissions.Status {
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
				return found
			}
			if err == nil {
				err = fmt.Errorf("it answered for %d permissions, not %d", len(found), len(permissions.Names()))
			}
		}
	}
	logf("permissions: a fresh check failed (%v): checking in the daemon itself", err)
	return checkHere()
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
	if s := g.permission(permissions.All[0].Name).state.Load(); s != nil {
		out.CheckedAt = &s.checkedAt
	}
	users := g.dependents()
	for _, info := range permissions.All {
		if v := g.permission(info.Name).view(users); all || len(v.Dependents) > 0 {
			out.Permissions = append(out.Permissions, v)
		}
	}
	return out, nil
}
