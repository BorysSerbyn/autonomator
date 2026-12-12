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
	"time"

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

func (p Permission) Name() string { return p.id }

func (p Permission) Unmet(a *App, _ bool) *problem.Problem {
	if !a.PermissionState().Of(p.id).Blocks() {
		return nil
	}
	return &problem.Problem{Fix: p.fix(),
		What: fmt.Sprintf("needs the %s permission, which isn't allowed for %s", permissions.Label(p.id), product.Name)}
}

func (p Permission) fix() string {
	if where, url := permissionPane(p.id); url == "" {
		return "turn it on for " + product.Name + strings.TrimRight(" "+where, " ")
	}
	return product.Command + " permissions request " + p.id
}

func (Permission) outcome() runstatus.Outcome { return "" }
func (Permission) untrusted(*App) string      { return "" }
func (Permission) called() string             { return "permission" }
func (p Permission) describe(a *App, r *DependencyRow) {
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

func (p Permission) View(a *App) PermissionView { return p.view(a, a.dependents()) }

func (p Permission) view(a *App, users dependents) PermissionView {
	where, url := permissionPane(p.id)
	v := PermissionView{Permission: p.id, Label: permissions.Label(p.id), Where: where, SettingsURL: url, Fix: p.fix(), Dependents: users.on(p)}
	v.stated(a.PermissionState().Of(p.id))
	return v
}

func (v *PermissionView) stated(s permissions.Status) {
	v.State, v.Blocks, v.Shown, v.StateText = s, s.Blocks(), s.Shown(), s.Text()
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

type PermissionRequest struct {
	PermissionView
	Asked        bool   `json:"asked" desc:"Asked is whether the scheduler asked the OS (the first time, macOS\nshows its prompt naming the app; after that only its settings change\nit); Why says why not."`
	Why          string `json:"why,omitempty"`
	Instructions string `json:"instructions,omitempty" desc:"Instructions say what I do now, while it isn't granted: answer the\nOS's prompt, or switch it on where it's turned on."`
}

func (r *PermissionRequest) instruct() {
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

func (a *App) RequestPermission(ctx context.Context, name string, now time.Time) (PermissionRequest, error) {
	if !permissions.Known(name) {
		return PermissionRequest{}, fmt.Errorf("unknown permission %q (one of: %s)", name, strings.Join(permissions.Names(), ", "))
	}
	out := PermissionRequest{PermissionView: Permission{name}.View(a)}
	out.instruct()
	if st, err := runstatus.Load(a.Layout.RunStatus()); err != nil || !st.SchedulerAlive(now) {
		out.Why = "the scheduler isn't running, and only it asks as " + product.Name + ": `" + product.Command + " login-items start` (opening " + product.Name + " runs it too)"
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
		out.Why = "the scheduler didn't take the request: `" + product.Command + " doctor` says why"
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
	out.Asked, out.Why = req.Asked, req.Why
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

type PermissionReport struct {
	CheckedAt   *time.Time       `json:"checkedAt,omitempty" desc:"CheckedAt is when the scheduler last checked (absent: never, so every\nstate is not-checked)."`
	Permissions []PermissionView `json:"permissions"`
}

func (a *App) PermissionReport(all bool) (PermissionReport, error) {
	state := a.PermissionState()
	out := PermissionReport{Permissions: []PermissionView{}}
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
