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

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

var (
	checkPermission      = sysenv.CheckPermission
	canRequestPermission = sysenv.CanRequestPermission
	requestPermission    = sysenv.RequestPermission
	permissionPane       = sysenv.PermissionPane
)

type Permission struct{ id string }

func (p Permission) Name() string           { return p.id }
func (Permission) Target() runstatus.Target { return runstatus.Target{Action: "show-setup"} }

type permissionObject struct {
	def   Permission
	state atomic.Pointer[permissionState]
}

type permissionState struct {
	status    permissions.Status
	checkedAt time.Time
}

func (p Permission) object() object { return &permissionObject{def: p} }

func (o *permissionObject) Name() string             { return o.def.id }
func (o *permissionObject) Target() runstatus.Target { return o.def.Target() }
func (o *permissionObject) Key() string              { return objectKey(o.def) }
func (o *permissionObject) Below() []Node            { return nil }
func (o *permissionObject) definition() Dependency   { return o.def }

func (o *permissionObject) gather(context.Context, *App) error { return nil }

func (o *permissionObject) status() permissions.Status {
	if s := o.state.Load(); s != nil {
		return s.status
	}
	return permissions.NotChecked
}

func (o *permissionObject) Problems() []problem.Problem {
	if !o.status().Blocks() {
		return nil
	}
	return []problem.Problem{{Fix: o.def.fix(), What: said.T("the " + permissions.Label(o.def.id) + " permission isn't allowed for " + product.Name), Severity: problem.Error, Setup: true, Blocks: true}}
}

func (p Permission) fix() said.Text {
	if where, url := permissionPane(p.id); url == "" {
		return said.T(strings.TrimRight("turn it on for "+product.Name+" "+where, " "))
	}
	return said.T(said.Cmd("permissions", "request", p.id))
}

func (Permission) outcome() runstatus.Outcome { return "" }
func (Permission) untrusted(*App) said.Text   { return said.Text{} }
func (Permission) called() string             { return "permission" }
func (p Permission) describe(a *App, r *DependencyFacts) {
	v := p.view(a, dependents{})
	r.Permission = &v
}

func (g *graph) permission(name string) *permissionObject {
	return g.hold(objectKey(Permission{name}), func() Node { return Permission{name}.object() }).(*permissionObject)
}

func (g *graph) holdPermissions() {
	for _, name := range permissions.Names() {
		g.permission(name)
	}
}

func (g *graph) checkPermissions() {
	found, at := checkAll(), time.Now()
	for _, name := range permissions.Names() {
		g.permission(name).state.Store(&permissionState{found[name], at})
	}
}

func (p Permission) view(a *App, users dependents) PermissionFacts {
	where, url := permissionPane(p.id)
	v := PermissionFacts{Permission: p.id, Label: permissions.Label(p.id), Where: where, SettingsURL: url, Fix: p.fix(), Dependents: users.on(p)}
	v.stated(a.held().permission(p.id).status())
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
	a, all := g.current(), q.All
	out := PermissionReportFacts{Permissions: []PermissionFacts{}}
	if s := g.permission(permissions.All[0].Name).state.Load(); s != nil {
		out.CheckedAt = &s.checkedAt
	}
	users := a.dependents()
	for _, info := range permissions.All {
		if v := (Permission{info.Name}).view(a, users); all || len(v.Dependents) > 0 {
			out.Permissions = append(out.Permissions, v)
		}
	}
	return out, users.err
}
