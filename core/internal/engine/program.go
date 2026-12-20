package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type program struct{ d *automations.Definition }

func (p *program) memories() bool                 { return false }
func (p *program) called() string                 { return "program" }
func (p *program) stopGrace() time.Duration       { return p.d.Program.StopGrace }
func (p *program) unusable(*App) *problem.Problem { return nil }
func (p *program) describe(a *App, v *HookFacts) {
	v.Program = programView(a, p.d.Stored.Secret, p.d.Name(), *p.d.Program)
}
func (p *program) inspect(context.Context, *App, *Automation, *HookFacts) {}

func (p *program) secrets() []programs.Secret { return p.d.Program.Secrets }

func (p *program) undeclaredOutcome() bool { return false }

func (p *program) config(_ *App, _ settings.Values, data string, c *RunConfig) error {
	c.WorkFolder, c.DryRunsNeedTrust = data, true
	return nil
}

func (p *program) problems(*App) []problem.Problem { return nil }

func (p *program) check(context.Context, *App, *readiness) {}

func (p *program) dependencies(*App) Dependencies {
	return programDependencies(p.d.Name(), *p.d.Program)
}

func (p *program) approval(*App) (trust.Approval, error) {
	sum, err := programs.Checksum(p.d.Program.Executable)
	if err != nil {
		return trust.Approval{}, fmt.Errorf("its executable can't be read: %w", err)
	}
	tp := &trust.Program{Executable: sum, Description: programs.ChecksumText(p.d.Source()), Writes: p.d.Program.Writes}
	for _, s := range p.d.Program.Secrets {
		tp.Secrets = append(tp.Secrets, s.Name)
	}
	return trust.Approval{Program: tp}, nil
}

func (p *program) run(ctx context.Context, a *App, rc runContext) (*RunResult, error) {
	res := &RunResult{}
	rec := a.graph.trustRecord(p.d.Name())
	sum, err := programs.Checksum(p.d.Program.Executable)
	if err != nil {
		return res, fmt.Errorf("its executable can't be read: %w", err)
	}
	if rec == nil || rec.Program == nil || rec.Program.Executable != sum {
		return res, said.Errorf("its executable isn't the one you trusted: review it with `%s`", rc.trustCommand)
	}
	vars := map[string]string{
		programs.TriggerEnv: rc.occ.Stored(),
		programs.ForEnv:     rc.occ.At().Format(time.RFC3339),
		programs.RunIDEnv:   rc.id,
	}
	if err := a.secretEnv(p.d.Stored.Secret, p.d.Name(), p.d.Program.Secrets, vars); err != nil {
		return res, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return res, err
	}
	if err := os.MkdirAll(rc.cfg.WorkFolder, 0o700); err != nil {
		return res, err
	}
	args := slices.Clone(p.d.Program.Args)
	if rc.dryRun && p.d.Program.Writes {
		args = append(args, programs.DryRunFlag)
	}
	args = append(args, programs.SplitArgs(rc.extra)...)
	inv := programs.Invocation{
		Executable: p.d.Program.Executable, Args: args, Dir: rc.cfg.WorkFolder,
		Env: programs.Environment(home, a.Layout.Config(), vars), Log: rc.log, StopGrace: p.d.Program.StopGrace,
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
	if err != nil && ctx.Err() == nil && !p.d.Program.Writes && slept(rc.started) {
		logTo(rc.log, "the computer slept during the run (%v); running it again", err)
		out, err = programs.Exec(ctx, inv)
	}
	if out != nil {
		out.DryRun, out.Checksum = rc.dryRun, sum
		out.Notified, out.NotifyProblems = p.notify(rc, out.NotifyLines)
		res.Program, res.Note = out, out.Summary
		res.Line = fmt.Sprintf("exit %d", out.ExitCode)
		if out.Summary != "" {
			res.Line += " · " + out.Summary
		}
	}
	return res, err
}

type programNotice struct {
	Title       string `json:"title"`
	Body        string `json:"body"`
	URL         string `json:"url"`
	Urgent      bool   `json:"urgent"`
	Acknowledge bool   `json:"acknowledge"`
}

func (p *program) notify(rc runContext, lines []string) (notified, problems []string) {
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
		case rc.dryRun && len(notified) >= notifications.MaxPerRun:
			dropped++
		case rc.dryRun:
			notified = append(notified, "would notify: "+n.Title)
		default:
			err := rc.submit(Changes{Notifications: []Notification{{Notification: notifications.Notification{
				Source: notifications.SourceRun, Title: words.Clip(n.Title, words.LineCap), Body: words.Clip(n.Body, words.BodyCap), Urgent: n.Urgent, Acknowledge: n.Acknowledge,
				Target: runstatus.Target{URL: n.URL}}}}})
			if errors.Is(err, notifications.ErrRunLimit) {
				dropped++
				continue
			}
			if err != nil {
				problems = append(problems, fmt.Sprintf("$%s line %d: %v", programs.NotifyEnv, i+1, err))
				continue
			}
			notified = append(notified, n.Title)
		}
	}
	if dropped > 0 {
		problems = append(problems, fmt.Sprintf("%d more notifications dropped: a run may ask for %d", dropped, notifications.MaxPerRun))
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
	f, err := os.CreateTemp("", "event-")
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
