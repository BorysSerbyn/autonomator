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
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

var (
	checkPermission      = sysenv.CheckPermission
	canRequestPermission = sysenv.CanRequestPermission
	requestPermission    = sysenv.RequestPermission
	permissionPane       = sysenv.PermissionPane
)

const (
	SourcePlugin  = "plugin"
	SourceWatcher = programs.KindWatcher
)

type PermissionSource struct {
	Kind string `json:"kind" jsonschema:"enum=plugin,enum=program,enum=hook,enum=watcher"`
	Name string `json:"name"`
}

type PermissionNeed struct {
	Permission  string             `json:"permission"`
	Label       string             `json:"label" desc:"Label is what the OS calls it (Input Monitoring)."`
	State       permissions.Status `json:"state" jsonschema:"enum=granted,enum=missing,enum=unknown,enum=unsupported,enum=not-checked" desc:"State is what the scheduler last found: granted, missing, unknown (it\ncan't be checked), unsupported (not on this OS) or not-checked\n(nothing recorded yet). Only missing and not-checked keep it from\nrunning."`
	By          []PermissionSource `json:"by"`
	Where       string             `json:"where,omitempty" desc:"Where says where it's turned on, following \"turn it on\" (\"in System\nSettings > Privacy & Security > Input Monitoring\"), and SettingsURL is\nthe address that opens it (absent where there's none)."`
	SettingsURL string             `json:"settingsUrl,omitempty"`
}

func (n PermissionNeed) Blocks() bool { return n.State.Blocks() }

type need struct {
	permission string
	by         PermissionSource
}

func needsOf(perms []string, by PermissionSource) []need {
	out := make([]need, len(perms))
	for i, p := range perms {
		out[i] = need{p, by}
	}
	return out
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

func (a *App) serverNeeds(servers []string) []need {
	var out []need
	for _, s := range servers {
		out = append(out, needsOf(a.ServerPermissions(s), PermissionSource{SourcePlugin, s})...)
	}
	return out
}

func permissionNames(ns []need) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.permission)
	}
	return permissions.Sorted(out)
}

func (a *App) PermissionState() *permissions.State {
	s, err := permissions.Load(a.Layout.Permissions())
	if err != nil {
		return nil
	}
	return s
}

func (a *App) merged(ns []need) []PermissionNeed {
	if len(ns) == 0 {
		return nil
	}
	state := a.PermissionState()
	var out []PermissionNeed
	for _, info := range permissions.All {
		var by []PermissionSource
		for _, n := range ns {
			if n.permission == info.Name && !slices.Contains(by, n.by) {
				by = append(by, n.by)
			}
		}
		if len(by) > 0 {
			out = append(out, a.permissionNeed(info.Name, state, by))
		}
	}
	return out
}

func (a *App) permissionNeed(name string, state *permissions.State, by []PermissionSource) PermissionNeed {
	where, url := permissionPane(name)
	if by == nil {
		by = []PermissionSource{}
	}
	return PermissionNeed{Permission: name, Label: permissions.Label(name), State: state.Of(name), By: by, Where: where, SettingsURL: url}
}

func (a *App) Permissions(x Item) []PermissionNeed { return a.merged(x.needs(a)) }

func blocked(needs []PermissionNeed) bool { return slices.ContainsFunc(needs, PermissionNeed.Blocks) }

func PermissionProblems(self string, needs []PermissionNeed) []Problem {
	var out []Problem
	for _, n := range needs {
		if !n.Blocks() {
			continue
		}
		who := whoNeeds(self, n.By)
		p := Problem{Permission: n.Permission, Open: n.SettingsURL, Fix: PermissionFix(n),
			Text: fmt.Sprintf("%s needs the %s permission, which isn't allowed for %s", who, n.Label, product.Name)}
		if len(n.By) == 1 && n.By[0].Kind == SourceWatcher && n.By[0].Name != self {
			p.Watcher = n.By[0].Name
		}
		out = append(out, p)
	}
	return out
}

func PermissionFix(n PermissionNeed) string {
	turnOn := "turn it on for " + product.Name
	if n.Where != "" {
		turnOn += " " + n.Where
	}
	if n.SettingsURL == "" {
		return turnOn
	}
	return "`" + product.Command + " permissions request " + n.Permission + "`, or " + turnOn
}

func whoNeeds(self string, by []PermissionSource) string {
	var parts []string
	for _, s := range by {
		if s.Name == self && s.Kind != SourcePlugin && s.Kind != SourceWatcher {
			parts = append(parts, "it")
			continue
		}
		parts = append(parts, "its "+s.Kind+" "+s.Name)
	}
	if len(parts) == 0 {
		return "it"
	}
	if slices.Contains(parts, "it") {
		return "it"
	}
	return strings.Join(parts, " and ")
}

func (a *App) RecordPermissions(now time.Time) ([]string, error) {
	found := checkAll()
	declared := a.allNeeds()
	var changed []string
	err := permissions.Update(a.Layout.Permissions(), func(s *permissions.State) {
		s.CheckedAt, s.Permissions = now, found
		needs := map[string]map[string]permissions.Status{}
		for name, perms := range declared {
			needs[name] = map[string]permissions.Status{}
			for _, p := range perms {
				needs[name][p] = s.Of(p)
			}
		}
		changed = permissions.Changed(s.Needs, needs)
		s.Needs = needs
	})
	return changed, err
}

func (a *App) allNeeds() map[string][]string {
	out := map[string][]string{}
	all, _ := a.items()
	for _, x := range all {
		out[x.Name()] = permissionNames(x.needs(a))
	}
	return out
}

func recordPermissions(a *App, ev *events, now time.Time) {
	changed, err := a.RecordPermissions(now)
	if err != nil {
		logf("permissions: %v", err)
	}
	if len(changed) == 0 {
		return
	}
	logf("permissions: changed for %s; their health starts afresh", strings.Join(changed, ", "))
	if err := runstatus.ResetHealth(a.Layout.RunStatus(), changed, now); err != nil {
		logf("run status: %v", err)
	}
	ev.runner.ClearErrors(changed)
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
	PermissionNeed
	Asked bool   `json:"asked" desc:"Asked is whether the scheduler asked the OS (the first time, macOS\nshows its prompt naming the app; after that only its settings change\nit); Why says why not."`
	Why   string `json:"why,omitempty"`
}

const (
	requestPoll   = 500 * time.Millisecond
	requestTake   = 10 * time.Second
	requestSettle = 3 * time.Second
)

func (a *App) RequestPermission(ctx context.Context, name string, now time.Time) (PermissionRequest, error) {
	if !permissions.Known(name) {
		return PermissionRequest{}, fmt.Errorf("unknown permission %q (one of: %s)", name, strings.Join(permissions.Names(), ", "))
	}
	out := PermissionRequest{PermissionNeed: a.permissionNeed(name, a.PermissionState(), nil)}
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
		if time.Now().After(deadline) || !sleepCtx(ctx, 100*time.Millisecond) {
			return done()
		}
	}
}

func servePermissionRequests(ctx context.Context, a *App, ev *events, reload func() (*App, error), f *follower) {
	t := time.NewTicker(requestPoll)
	defer t.Stop()
	dir := a.Layout.PermissionRequests()
	var mu sync.Mutex
	asking := map[string]bool{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if err := os.Remove(filepath.Join(dir, name)); err != nil || !permissions.Known(name) {
				continue
			}
			ok, why := canRequestPermission(name)
			mu.Lock()
			already := asking[name]
			asking[name] = asking[name] || ok
			mu.Unlock()
			if err := permissions.Update(a.Layout.Permissions(), func(s *permissions.State) {
				if s.Requests == nil {
					s.Requests = map[string]permissions.Request{}
				}
				s.Requests[name] = permissions.Request{At: time.Now(), Asked: ok, Why: why}
			}); err != nil {
				logf("permissions: %v", err)
			}
			go f.follow(ctx, a, name)
			if !ok {
				logf("permissions: can't ask the OS for %s: %s", name, why)
				continue
			}
			if already {
				continue
			}
			logf("permissions: asking the OS for %s", name)
			go func() {
				requestPermission(name)
				mu.Lock()
				delete(asking, name)
				mu.Unlock()
				cur, err := reload()
				if err != nil {
					logf("permissions: %v", err)
					return
				}
				recordPermissions(cur, ev, time.Now())
				logf("permissions: %s is %s", name, cur.PermissionState().Of(name))
				if err := cur.SyncStatus(time.Now()); err != nil {
					logf("run status: %v", err)
				}
				f.wake.poke()
			}()
		}
	}
}

type PermissionUse struct {
	Kind    string             `json:"kind" jsonschema:"enum=routine,enum=program,enum=hook,enum=watcher"`
	Name    string             `json:"name"`
	Enabled bool               `json:"enabled" desc:"Enabled is whether it's on: a routine or a hook enabled, a watcher not\npaused."`
	By      []PermissionSource `json:"by" desc:"By is what declares the permission for it."`
}

type PermissionStatus struct {
	PermissionNeed
	NeededBy []PermissionUse `json:"neededBy"`
}

type PermissionReport struct {
	CheckedAt   *time.Time         `json:"checkedAt,omitempty" desc:"CheckedAt is when the scheduler last checked (absent: never, so every\nstate is not-checked)."`
	Permissions []PermissionStatus `json:"permissions"`
}

func (a *App) PermissionReport(all bool) (PermissionReport, error) {
	items, err := a.items()
	if err != nil {
		return PermissionReport{}, err
	}
	uses := map[string][]PermissionUse{}
	for _, x := range items {
		on, _ := a.Enabled(x)
		for _, n := range a.merged(x.needs(a)) {
			uses[n.Permission] = append(uses[n.Permission], PermissionUse{Kind: x.Store().Noun, Name: x.Name(), Enabled: on, By: n.By})
		}
	}
	state := a.PermissionState()
	out := PermissionReport{Permissions: []PermissionStatus{}}
	if state != nil {
		at := state.CheckedAt
		out.CheckedAt = &at
	}
	for _, info := range permissions.All {
		used := uses[info.Name]
		if len(used) == 0 && !all {
			continue
		}
		var by []PermissionSource
		for _, u := range used {
			for _, s := range u.By {
				if !slices.Contains(by, s) {
					by = append(by, s)
				}
			}
		}
		if used == nil {
			used = []PermissionUse{}
		}
		out.Permissions = append(out.Permissions, PermissionStatus{PermissionNeed: a.permissionNeed(info.Name, state, by), NeededBy: used})
	}
	return out, nil
}
