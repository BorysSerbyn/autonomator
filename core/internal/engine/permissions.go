package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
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

type permissionState struct{ blocked bool }

func (p Permission) object() object { return &permissionObject{def: p} }

func (o *permissionObject) Name() string             { return o.def.id }
func (o *permissionObject) Target() runstatus.Target { return o.def.Target() }
func (o *permissionObject) Below() []Node            { return nil }
func (o *permissionObject) definition() Dependency   { return o.def }

func (o *permissionObject) gather(_ context.Context, a *App) error {
	o.state.Store(&permissionState{a.PermissionState().Of(o.def.id).Blocks()})
	return nil
}

func (o *permissionObject) Problems() []problem.Problem {
	if s := o.state.Load(); s == nil || !s.blocked {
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

func (a *App) PermissionState() *permissions.State {
	s, err := permissions.Load(a.Layout.Permissions())
	if err != nil {
		return nil
	}
	return s
}

func (p Permission) View(a *App) PermissionFacts { return p.view(a, a.dependents()) }

func (p Permission) view(a *App, users dependents) PermissionFacts {
	where, url := permissionPane(p.id)
	v := PermissionFacts{Permission: p.id, Label: permissions.Label(p.id), Where: where, SettingsURL: url, Fix: p.fix(), Dependents: users.on(p)}
	v.stated(a.PermissionState().Of(p.id))
	return v
}

func (v *PermissionFacts) stated(s permissions.Status) {
	v.State, v.Blocks, v.Shown = s, s.Blocks(), s.Shown()
}

func (a *App) RecordPermissions(now time.Time) error {
	found := checkAll()
	return permissions.Update(a.Layout.Permissions(), func(s *permissions.State) { s.CheckedAt, s.Permissions = now, found })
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
	logf("permissions: a fresh check failed (%v): checking in the scheduler itself", err)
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

const (
	requestTake   = 10 * time.Second
	requestSettle = 3 * time.Second
)

func (a *App) RequestPermission(ctx context.Context, name string, now time.Time) (PermissionRequestFacts, error) {
	if !permissions.Known(name) {
		return PermissionRequestFacts{}, fmt.Errorf("unknown permission %q (one of: %s)", name, strings.Join(permissions.Names(), ", "))
	}
	out := PermissionRequestFacts{PermissionFacts: Permission{name}.View(a)}
	out.instruct()
	if !filelock.Held(a.Layout.DaemonLock()) {
		out.Why = said.T("the scheduler isn't running, and only it asks as "+product.Name+": `", said.Cmd("login-items", "start"), "` (opening "+product.Name+" runs it too)")
		return out, nil
	}
	dir := a.Layout.PermissionRequests()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return out, err
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(now.Format(time.RFC3339)+"\n"), 0o600); err != nil {
		return out, err
	}
	taken := waitFor(ctx, requestTake, func() bool {
		_, err := os.Stat(path)
		return errors.Is(err, os.ErrNotExist)
	})
	if !taken {
		_ = os.Remove(path)
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		out.Why = said.T("the scheduler didn't take the request: `", said.Cmd("doctor"), "` says why")
		return out, nil
	}
	var req permissions.Request
	waitFor(ctx, requestSettle, func() bool {
		s := a.PermissionState()
		if s == nil {
			return false
		}
		r, ok := s.Requests[name]
		if !ok || r.At.Before(now.Truncate(time.Second)) {
			return false
		}
		req = r
		return !r.Asked || s.Of(name) == permissions.Granted
	})
	out.Asked = req.Asked
	if req.Why != "" {
		out.Why = said.T(req.Why)
	}
	out.stated(a.PermissionState().Of(name))
	out.instruct()
	return out, nil
}

func waitFor(ctx context.Context, d time.Duration, done func() bool) bool {
	deadline := time.Now().Add(d)
	for {
		if done() {
			return true
		}
		if time.Now().After(deadline) || !sysenv.Wait(ctx, 100*time.Millisecond) {
			return done()
		}
	}
}

type PermissionReportFacts struct {
	CheckedAt   *time.Time        `json:"checkedAt,omitempty"`
	Permissions []PermissionFacts `json:"permissions"`
}

func (a *App) PermissionReport(all bool) (PermissionReportFacts, error) {
	state := a.PermissionState()
	out := PermissionReportFacts{Permissions: []PermissionFacts{}}
	if state != nil {
		at := state.CheckedAt
		out.CheckedAt = &at
	}
	users := a.dependents()
	for _, info := range permissions.All {
		if v := (Permission{info.Name}).view(a, users); all || len(v.Dependents) > 0 {
			out.Permissions = append(out.Permissions, v)
		}
	}
	return out, users.err
}
