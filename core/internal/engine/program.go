package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type program struct {
	p     programs.Program
	owner *Store
}

func (p *program) Name() string                                            { return p.p.Name }
func (p *program) kind() string                                            { return "program" }
func (p *program) Path() string                                            { return p.p.Path }
func (p *program) Description() string                                     { return p.p.Description }
func (p *program) Source() string                                          { return p.p.Source }
func (p *program) Settings() []settings.Setting                            { return p.p.Settings(p.owner.Key(p.p.Name, "")) }
func (p *program) Store() *Store                                           { return p.owner }
func (p *program) memories() bool                                          { return false }
func (p *program) called(noun string) string                               { return strings.TrimSuffix("program "+noun, " routine") }
func (p *program) unusable(*App) *problem.Problem                          { return nil }
func (p *program) describe(a *App, v *HookView)                            { v.Program = a.ProgramView(p.owner, p.p) }
func (p *program) inspect(_ context.Context, a *App, _ *Hook, v *HookView) { p.describe(a, v) }

func (a *App) IsProgram(name string) bool { return programStore.Exists(a.Layout, name) }

func init() {
	programStore.load = folderLoad(programStore, programs.In, func(Layout) func(programs.Program) Installation {
		return func(p programs.Program) Installation { return routineOf(&program{p: p, owner: programStore}) }
	})
	programStore.add = func(a *App, name, from string, replace bool) (string, error) {
		p, err := a.AddProgram(name, from, replace)
		return p.Path, err
	}
}

func (a *App) AddProgram(name, from string, replace bool) (programs.Program, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return programs.Program{}, err
	}
	parsed, err := programs.Parse(name, string(raw))
	if err != nil {
		return programs.Program{}, err
	}
	if err := a.secretNameFree(programStore, name, parsed.Secrets); err != nil {
		return programs.Program{}, err
	}
	return add(a, programStore, programs.In(a.Layout.Programs()), name, from, replace, parsed.Settings(programStore.Key(name, "")))
}
func (p *program) secrets() []programs.Secret { return p.p.Secrets }

func (p *program) prompt() (*routines.Routine, *routines.Set) { return nil, nil }
func (p *program) program() *programs.Program                 { return &p.p }

func (p *program) undeclaredOutcome() bool { return false }

func (p *program) config(_ *App, _ settings.Values, data string, c *RunConfig) error {
	c.WorkFolder, c.DryRunsNeedTrust = data, true
	return nil
}

func (p *program) problems(*App) []problem.Problem { return nil }

func (p *program) check(context.Context, *App, *Readiness) {}

func (p *program) dependencies(*App) Dependencies { return programDependencies(p.p) }

func (p *program) approval(*App) (trust.Approval, error) {
	sum, err := programs.Checksum(p.p.Executable)
	if err != nil {
		return trust.Approval{}, fmt.Errorf("its executable can't be read: %w", err)
	}
	tp := &trust.Program{Executable: sum, Description: programs.ChecksumText(p.p.Source), Writes: p.p.Writes}
	for _, s := range p.p.Secrets {
		tp.Secrets = append(tp.Secrets, s.Name)
	}
	return trust.Approval{Program: tp}, nil
}

func (p *program) run(ctx context.Context, a *App, rc runContext) (*RunResult, error) {
	res := &RunResult{}
	rec, ok, err := a.trustedRecord(p.p.Name)
	if err != nil {
		return res, err
	}
	sum, err := programs.Checksum(p.p.Executable)
	if err != nil {
		return res, fmt.Errorf("its executable can't be read: %w", err)
	}
	if !ok || rec.Program == nil || rec.Program.Executable != sum {
		return res, errors.New("its executable isn't the one you trusted: review it with `" + rc.trustCommand + "`")
	}
	vars := map[string]string{
		programs.TriggerEnv: rc.occ.Stored(),
		programs.ForEnv:     rc.occ.At().Format(time.RFC3339),
		programs.RunIDEnv:   rc.id,
	}
	if err := a.secretEnv(p.owner, p.p.Name, p.p.Secrets, vars); err != nil {
		return res, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return res, err
	}
	if err := os.MkdirAll(rc.cfg.WorkFolder, 0o700); err != nil {
		return res, err
	}
	args := p.p.Args
	if rc.dryRun && p.p.Writes {
		args = append(append([]string{}, args...), programs.DryRunFlag)
	}
	inv := programs.Invocation{
		Executable: p.p.Executable, Args: args, Dir: rc.cfg.WorkFolder,
		Env: programs.Environment(home, vars), Log: rc.log, Inherit: rc.inherit, StopGrace: p.p.StopGrace,
	}
	if len(rc.events) > 0 {
		f, err := eventFile(rc.events[len(rc.events)-1])
		if err != nil {
			return res, err
		}
		defer func() { _ = os.Remove(f) }()
		inv.Stdin = f
	}
	out, err := programs.Exec(ctx, inv)
	if err != nil && ctx.Err() == nil && !p.p.Writes && slept(rc.started) {
		logTo(rc.log, "the computer slept during the run (%v); running it again", err)
		out, err = programs.Exec(ctx, inv)
	}
	if out != nil {
		out.DryRun, out.Checksum = rc.dryRun, sum
		out.Notified, out.NotifyProblems = p.notify(a, rc, out.NotifyLines)
		res.Program, res.Note = out, out.Summary
		res.Line = fmt.Sprintf("exit %d", out.ExitCode)
		if out.Summary != "" {
			res.Line += " · " + out.Summary
		}
	}
	return res, err
}

const NotifyLimit = 20

type programNotice struct {
	Title       string `json:"title"`
	Body        string `json:"body"`
	URL         string `json:"url"`
	Urgent      bool   `json:"urgent"`
	Acknowledge bool   `json:"acknowledge"`
}

func (p *program) notify(a *App, rc runContext, lines []string) (notified, problems []string) {
	dropped := 0
	for i, line := range lines {
		var n programNotice
		dec := json.NewDecoder(strings.NewReader(line))
		dec.DisallowUnknownFields()
		err := dec.Decode(&n)
		if err == nil {
			err = notifications.Valid(n.Title, n.Body, n.URL, n.Acknowledge)
		}
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("$%s line %d: %v", programs.NotifyEnv, i+1, err))
		case len(notified) >= NotifyLimit:
			dropped++
		case rc.dryRun:
			notified = append(notified, "would notify: "+n.Title)
		default:
			_, err := addRunNotification(a.Layout, rc.x.Name(), rc.x.IsHook(), rc.id,
				pluginapi.Notice{Title: n.Title, Body: n.Body, URL: n.URL, Urgent: n.Urgent, Acknowledge: n.Acknowledge}, time.Now())
			if err != nil {
				problems = append(problems, fmt.Sprintf("$%s line %d: %v", programs.NotifyEnv, i+1, err))
				continue
			}
			notified = append(notified, n.Title)
		}
	}
	if dropped > 0 {
		problems = append(problems, fmt.Sprintf("%d more notifications dropped: a run may ask for %d", dropped, NotifyLimit))
	}
	for _, line := range problems {
		logTo(rc.log, "%s", line)
	}
	return notified, problems
}

func eventFile(ev occurrence.Observed) (string, error) {
	m := ev.Map()
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "hook-event-")
	if err != nil {
		return "", err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), f.Close()
}
