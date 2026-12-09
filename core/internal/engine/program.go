package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type program struct {
	p programs.Program
}

func (p *program) Name() string                 { return p.p.Name }
func (p *program) Kind() Kind                   { return KindProgram }
func (p *program) Path() string                 { return p.p.Path }
func (p *program) Description() string          { return p.p.Description }
func (p *program) Source() string               { return p.p.Source }
func (p *program) Settings() []settings.Setting { return p.p.Settings() }
func (p *program) Store() *Store                { return programStore }

func init() {
	programStore.load = folderLoad(programStore, programs.In, func(Layout) func(programs.Program) Item {
		return func(p programs.Program) Item { return routineOf(&program{p: p}) }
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
	if err := a.secretNameFree(name, programStore.Noun, parsed.Secrets); err != nil {
		return programs.Program{}, err
	}
	return add(a, programStore, programs.In(a.Layout.Programs()), name, from, replace, parsed.Settings())
}
func (p *program) secrets() []programs.Secret { return p.p.Secrets }

func (p *program) prompt() (*routines.Routine, *routines.Set) { return nil, nil }
func (p *program) program() *programs.Program                 { return &p.p }

func (p *program) undeclaredOutcome() bool { return false }
func (p *program) signIns() []SignInNeed   { return nil }

func (p *program) config(_ *App, _ settings.Values, data string, c *RunConfig) error {
	c.WorkFolder, c.DryRunsNeedTrust = data, true
	return nil
}

func (p *program) problems(*App) []problem.Problem { return nil }

func (p *program) check(_ context.Context, a *App, rd *Readiness) {
	for _, s := range p.p.Secrets {
		switch _, stored, err := signin.Stored(a.Plugins.Secrets, ItemSecret(p.p.Kind, p.p.Name, s)); {
		case err != nil:
			rd.Problems = append(rd.Problems, problem.Problem{Text: fmt.Sprintf("its secret %s can't be read: %v", s.Name, err)})
		case !stored:
			rd.Problems = append(rd.Problems, problem.Problem{Text: fmt.Sprintf("its secret %s isn't stored", s.Name), Fix: product.Command + " auth login " + p.p.Name})
		}
	}
}

func (p *program) needs(*App) []need {
	return needsOf(p.p.Permissions, PermissionSource{p.p.Kind, p.p.Name})
}

func (p *program) reaches(*App) []string {
	if len(p.p.Secrets) == 0 {
		return nil
	}
	return []string{p.p.Name}
}

func (p *program) approval(*App) (trust.Approval, error) {
	sum, err := programs.Checksum(p.p.Executable)
	if err != nil {
		return trust.Approval{}, fmt.Errorf("its executable can't be read: %w", err)
	}
	tp := &trust.Program{Executable: sum, Description: programs.ChecksumText(p.p.Source), Writes: p.p.Writes}
	for _, s := range p.p.Secrets {
		tp.Secrets = append(tp.Secrets, s.Name)
	}
	return trust.Approval{Program: tp, Permissions: p.p.Permissions}, nil
}

func (p *program) run(ctx context.Context, a *App, rc runContext) (*RunResult, error) {
	res := &RunResult{Kind: KindProgram}
	trusted, _, err := a.TrustStore().Load()
	if err != nil {
		return res, err
	}
	sum, err := programs.Checksum(p.p.Executable)
	if err != nil {
		return res, fmt.Errorf("its executable can't be read: %w", err)
	}
	if rec, ok := trusted.Routines[p.p.Name]; !ok || rec.Program == nil || rec.Program.Executable != sum {
		return res, errors.New("its executable isn't the one you trusted: review it with `" + product.Command + " routines trust " + p.p.Name + "`")
	}
	vars := map[string]string{
		programs.TriggerEnv: rc.occ.Trigger(),
		programs.ForEnv:     rc.occ.At().Format(time.RFC3339),
		programs.RunIDEnv:   rc.id,
	}
	for _, s := range p.p.Secrets {
		v, stored, err := signin.Stored(a.Plugins.Secrets, ItemSecret(p.p.Kind, p.p.Name, s))
		switch {
		case err != nil:
			return res, fmt.Errorf("its secret %s can't be read: %w", s.Name, err)
		case !stored:
			return res, &mcp.NeedsReauthError{Server: p.p.Name, Cause: fmt.Errorf("its secret %s isn't stored", s.Name)}
		}
		vars[s.Env] = v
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
		Env: programs.Environment(home, vars), Log: rc.log,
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
			_, err := addRunNotification(a.Layout, rc.subject.name, rc.subject.hook, rc.id,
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
	if ev.Stream != "" {
		m["watcher"] = ev.Stream
	}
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
