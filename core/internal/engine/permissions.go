package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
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
	tending
	id      string
	state   state.Value[permissionState]
	request state.Value[askedFor]
}

type askedFor struct {
	at  time.Time
	was permissions.Status
}

func (p *Permission) Name() string           { return p.id }
func (*Permission) Target() runstatus.Target { return runstatus.Target{Action: "show-setup"} }
func (p *Permission) Implies() desired.Says {
	return desired.Says{}.Hearing((&permissionSystem{}).Key())
}

type permissionState struct {
	status    permissions.Status
	checkedAt time.Time
}

func (s *permissionState) is() permissions.Status {
	if s != nil {
		return s.status
	}
	return permissions.NotChecked
}

func (p *Permission) judged(is *permissionState, hooks hooksGo) (v statustree.Verdict) {
	if is.is().Blocks() {
		v.Problems = []problem.Problem{{Fix: p.fix(), What: said.T("the " + permissions.Label(p.id) + " permission isn't allowed for " + product.Name), Severity: problem.Error, Setup: true, Step: p.step()}}
	}
	return hooks.shownIn(v)
}

func (p *Permission) step() problem.Step {
	means, _, _ := strings.Cut(permissions.Means(p.id), " (")
	step := problem.Step{Title: "Allow " + permissions.Label(p.id), Detail: product.Name + " needs it for " + means + "."}
	if where, url := permissionPane(p.id); url == "" {
		step.Detail += " " + strings.TrimSpace("Turn it on "+where) + "."
	}
	return step
}

func (p *Permission) fix() said.Text {
	if where, url := permissionPane(p.id); url == "" {
		return said.T(strings.TrimRight("turn it on for "+product.Name+" "+where, " "))
	}
	return said.T(said.Cmd("permissions", "request", p.id))
}

func (p *Permission) check() Hook {
	if s := lineTo[*permissionSystem](p); s != nil {
		return s.check()
	}
	return nil
}

func (p *Permission) found() *permissionsFound {
	if s := lineTo[*permissionSystem](p); s != nil {
		return s.found.Load()
	}
	return nil
}

func (*Permission) called() string { return "permission" }

const permissionKey = "permission:"

func (p *Permission) Key() string { return permissionKey + p.Name() }

func (g *graph) permission(name string) *Permission { return known(g, &Permission{id: name}) }

func (*permissionSystem) Implies() (says desired.Says) {
	for _, id := range permissions.Names() {
		says.Implies = append(says.Implies, permissionKey+id)
	}
	return says
}

type permissionSystem struct {
	leafOfTheApp
	tending
	found state.Value[permissionsFound]
}

type permissionsFound struct {
	statuses map[string]permissions.Status
	at       time.Time
}

func (g *graph) permissionSystem() *permissionSystem { return known(g, &permissionSystem{}) }

func (*permissionSystem) Name() string             { return "permissions" }
func (n *permissionSystem) Key() string            { return n.Name() }
func (*permissionSystem) Target() runstatus.Target { return runstatus.Target{Action: "show-setup"} }

func checkPermissions(_ context.Context, _ *App, _ sequencer.Fired) (ownChange[*permissionSystem], error) {
	started := time.Now()
	statuses, err := checkAll()
	return func(w state.Write, n *permissionSystem) error {
		return n.found.Holds(w, permissionsFound{statuses, started})
	}, err
}

func (p *Permission) learns(is *permissionsFound) bool {
	r := p.request.Load()
	answered := r != nil && !p.checkedSince(r.at) && !is.at.Before(r.at)
	return answered || p.state.Load().is() != is.statuses[p.id]
}

func (p *Permission) toTakeIn() (string, bool) {
	is := p.found()
	if is == nil || !p.learns(is) {
		return "", false
	}
	return is.at.String(), true
}

func takeAnswer(context.Context, *App, tryAgain) (ownChange[*Permission], error) {
	return func(w state.Write, p *Permission) error {
		is := p.found()
		return p.state.Holds(w, permissionState{is.statuses[p.id], is.at})
	}, nil
}

const followingRequests = "follow permission requests"

func (g *graph) followRequests(ctx context.Context, _ string, w io.Writer) error {
	events := streams.NewEmitter(w)
	var emitted time.Time
	for {
		changed := g.state.Changes()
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

func (g *graph) followed(now time.Time) (latest time.Time, following bool) {
	for p := range all[*Permission](g) {
		if r := p.request.Load(); r != nil && now.Before(r.at.Add(followFor)) && (p.state.Load().is() == r.was || p.state.Load().is() == permissions.NotChecked) {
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

func (p *Permission) ask(*App) toOutside {
	r := p.request.Load()
	if r == nil {
		return toOutside{}
	}
	return doing(func(context.Context) error {
		if ok, _ := canRequestPermission(p.id); ok {
			logf("permissions: asking the OS for %s", p.id)
			askTheOSFor(p.id)
		} else {
			logf("permissions: can't ask the OS for %s", p.id)
		}
		return nil
	}).onceFor(r.at.Format(time.RFC3339Nano))
}

type permissionRequested struct {
	Name string
	At   time.Time
}

func (c *permissionRequested) apply(w state.Write, g *graph) error {
	p := g.permission(c.Name)
	return p.request.Holds(w, askedFor{at: c.At, was: p.state.Load().is()})
}

func (p *Permission) described(is *statustree.Status, state *permissionState) DependencyFacts {
	where, url := permissionPane(p.id)
	v := PermissionFacts{Permission: p.id, Label: permissions.Label(p.id), Where: where, SettingsURL: url, Fix: p.fix(), Problems: problem.Reasons(statustree.Reaching(is))}
	v.stated(state.is())
	return DependencyFacts{Permission: &v}
}

func (p *Permission) view(users dependents) PermissionFacts {
	v := *whatItSays(p).Permission
	v.Dependents = users.on(p)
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

func (c *Client) PermissionReport(all bool) (PermissionReportFacts, error) {
	return answered[PermissionReportFacts](c, &permissionsAsked{all})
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
		ds.Add(permissionKey+name, false)
	}
	return ds
}
