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
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/former"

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

type PermissionView struct {
	Permission  string             `json:"permission"`
	Label       string             `json:"label" desc:"Label is what the OS calls it (Input Monitoring)."`
	State       permissions.Status `json:"state" jsonschema:"enum=granted,enum=missing,enum=unknown,enum=unsupported,enum=not-checked" desc:"State is what the scheduler last found: granted, missing, unknown (it\ncan't be checked), unsupported (not on this OS) or not-checked\n(nothing recorded yet). Only missing and not-checked keep it from\nrunning."`
	By          []DependentView    `json:"by,omitempty" desc:"By is what declares it for what needs it; absent in permissions list,\nwhose neededBy says it."`
	Where       string             `json:"where,omitempty" desc:"Where says where it's turned on, following \"turn it on\" (\"in System\nSettings > Privacy & Security > Input Monitoring\"), and SettingsURL is\nthe address that opens it (absent where there's none)."`
	SettingsURL string             `json:"settingsUrl,omitempty"`
	Fix         string             `json:"fix,omitempty" desc:"Fix says how to grant it: the command that asks the OS, or where it's\nturned on."`
	NeededBy    []PermissionUse    `json:"neededBy,omitempty" desc:"NeededBy is everything that needs it, in permissions list."`
}

func (n PermissionView) Blocks() bool { return n.State.Blocks() }

type Permission struct{ id string }

func (p Permission) Name() string { return p.id }

func (p Permission) Unmet(a *App, off bool) *problem.Problem {
	if off {
		return cantBeOff("needs the " + p.id + " permission")
	}
	n := p.View(a)
	if !n.Blocks() {
		return nil
	}
	return &problem.Problem{Permission: p.id, Open: n.SettingsURL, Fix: n.Fix,
		Text: fmt.Sprintf("needs the %s permission, which isn't allowed for %s", n.Label, product.Name)}
}

func (a *App) ServerPermissions(server string) []string {
	if perms, ok := a.Config.Permissions[server]; ok {
		return perms
	}
	if p, ok := a.Plugins.Find(server); ok {
		return permissions.Sorted(p.Permissions)
	}
	return nil
}

func (a *App) PermissionState() *permissions.State {
	s, err := permissions.Load(a.Layout.Permissions())
	if err != nil {
		return nil
	}
	return s
}

func (p Permission) View(a *App) PermissionView {
	where, url := permissionPane(p.id)
	v := PermissionView{Permission: p.id, Label: permissions.Label(p.id), State: a.PermissionState().Of(p.id), Where: where, SettingsURL: url}
	v.Fix = "turn it on for " + product.Name + strings.TrimRight(" "+where, " ")
	if url != "" {
		v.Fix = "`" + product.Command + " permissions request " + p.id + "`, or " + v.Fix
	}
	return v
}

func (a *App) permissionViews(x Installation, ns []node) []PermissionView {
	by := map[string][]DependentView{}
	for p, n := range reachedOf[Permission](ns) {
		by[p.id] = slices.Clone(n.by)
		if i := slices.Index(by[p.id], DependentView{}); i >= 0 {
			by[p.id][i] = DependentView{Kind: x.Store().Noun, Name: x.Name()}
		}
	}
	var out []PermissionView
	for _, info := range permissions.All {
		if b := by[info.Name]; b != nil {
			v := Permission{info.Name}.View(a)
			v.By = b
			out = append(out, v)
		}
	}
	return out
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
	Asked bool   `json:"asked" desc:"Asked is whether the scheduler asked the OS (the first time, macOS\nshows its prompt naming the app; after that only its settings change\nit); Why says why not."`
	Why   string `json:"why,omitempty"`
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
	out.State = a.PermissionState().Of(name)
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

type PermissionUse struct {
	Kind    string          `json:"kind" jsonschema:"enum=routine,enum=program,enum=hook,enum=stream"`
	Name    string          `json:"name"`
	Enabled bool            `json:"enabled" desc:"Enabled is whether it's on: a routine or a hook enabled, a stream not\npaused."`
	By      []DependentView `json:"by" desc:"By is what declares the permission for it."`
}

func (u *PermissionUse) UnmarshalJSON(b []byte) error {
	type plain PermissionUse
	return former.Unmarshal(b, (*plain)(u))
}

type PermissionReport struct {
	CheckedAt   *time.Time       `json:"checkedAt,omitempty" desc:"CheckedAt is when the scheduler last checked (absent: never, so every\nstate is not-checked)."`
	Permissions []PermissionView `json:"permissions"`
}

func (a *App) PermissionReport(all bool) (PermissionReport, error) {
	installations, err := a.installations()
	if err != nil {
		return PermissionReport{}, err
	}
	uses := map[string][]PermissionUse{}
	for _, x := range installations {
		on, _ := a.Enabled(x)
		for _, n := range a.permissionViews(x, x.Dependencies(a).walk(a)) {
			uses[n.Permission] = append(uses[n.Permission], PermissionUse{Kind: x.Store().Noun, Name: x.Name(), Enabled: on, By: n.By})
		}
	}
	state := a.PermissionState()
	out := PermissionReport{Permissions: []PermissionView{}}
	if state != nil {
		at := state.CheckedAt
		out.CheckedAt = &at
	}
	for _, info := range permissions.All {
		used := uses[info.Name]
		if len(used) == 0 && !all {
			continue
		}
		v := Permission{info.Name}.View(a)
		v.NeededBy = used
		out.Permissions = append(out.Permissions, v)
	}
	return out, nil
}
