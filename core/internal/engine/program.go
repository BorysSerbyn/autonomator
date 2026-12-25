package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func programApproval(d automations.Definition) trust.Approval {
	tp := &trust.Program{Executable: d.Program.Checksum, Description: programs.ChecksumText(d.Source()), Writes: d.Program.Writes}
	for _, s := range d.Program.Secrets {
		tp.Secrets = append(tp.Secrets, s.Name)
	}
	return trust.Approval{Program: tp}
}

func runProgram(ctx context.Context, a *App, rc runContext) (*RunResult, error) {
	def, folder := rc.def, rc.def.Config.WorkFolder
	p := *def.Program
	res := &RunResult{}
	vars := map[string]string{
		programs.TriggerEnv: rc.occ.Stored(),
		programs.ForEnv:     rc.occ.At().Format(time.RFC3339),
		programs.RunIDEnv:   rc.id,
	}
	if err := a.secretEnv(Hooks, def.Name(), p.Secrets, vars); err != nil {
		return res, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return res, err
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return res, err
	}
	args := slices.Clone(p.Args)
	if rc.dryRun && p.Writes {
		args = append(args, programs.DryRunFlag)
	}
	args = append(args, programs.SplitArgs(rc.extra)...)
	inv := programs.Invocation{
		Executable: p.Executable, Checksum: p.Checksum, Args: args, Dir: folder,
		Env: programs.Environment(home, a.Layout.Config(), vars), Log: rc.log, StopGrace: p.StopGrace, Reports: true,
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
	if err != nil && ctx.Err() == nil && !p.Writes && slept(rc.started) {
		logTo(rc.log, "the computer slept during the run (%v); running it again", err)
		out, err = programs.Exec(ctx, inv)
	}
	if out != nil {
		out.DryRun, out.Checksum = rc.dryRun, p.Checksum
		out.Notified, out.NotifyProblems = notifyFrom(rc, out.NotifyLines)
		res.Program, res.Note = out, out.Summary
		res.Line = fmt.Sprintf("exit %d", out.ExitCode)
		if out.Summary != "" {
			res.Line += " · " + out.Summary
		}
	}
	return res, notTrusted(err, def)
}

func notifyFrom(rc runContext, lines []string) (notified, problems []string) {
	dropped := 0
	for i, line := range lines {
		n, err := noticeIn([]byte(line))
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("$%s line %d: %v", programs.NotifyEnv, i+1, err))
		case rc.dryRun && len(notified) >= notifications.MaxPerRun:
			dropped++
		case rc.dryRun:
			notified = append(notified, "would notify: "+n.Title)
		default:
			err := rc.submit(n.told())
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
