package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func (o *CommandsOwn) RecordStatusLine(in []byte, now time.Time) (mine string) {
	protocol, err := claudecode.ForStatusLine(in)
	if err != nil {
		protocol = claudecode.Protocols.Oldest()
	} else if session, weekly, err := protocol.StatusLineUsage(in); err == nil {
		_ = usage.RecordStatusLine(o.Layout.PlanUsage(), session, weekly, now)
	}
	format, err := protocol.StatusLine()
	if err != nil {
		return ""
	}
	mine, _ = statusline.Original(format, o.Layout.StatusLine())
	return mine
}

type StatusLineOutput struct {
	Installed bool   `json:"installed" desc:"Installed is whether Claude Code's status line runs the app's command."`
	Wraps     string `json:"wraps,omitempty" desc:"Wraps is the status line command of mine the app runs (empty: none)."`
}

func (o *CommandsOwn) SetStatusLine(command string) (StatusLineOutput, error) {
	format, err := claudecode.StatusLine(o.Layout.agentCLIs())
	if err != nil {
		return StatusLineOutput{}, err
	}
	if command != "" {
		err = statusline.Install(format, o.Layout.StatusLine(), command+" "+statusline.Marker)
	} else {
		err = o.UninstallStatusLine()
	}
	if err != nil {
		return StatusLineOutput{}, err
	}
	o.asksToCheck(Providers.node(claudecode.Name))
	out := StatusLineOutput{}
	out.Installed, _ = statusline.Installed(format)
	out.Wraps, _ = statusline.Original(format, o.Layout.StatusLine())
	return out, nil
}

func (o *CommandsOwn) UninstallStatusLine() error {
	return claudecode.UninstallStatusLine(o.Layout.agentCLIs())
}

func (a *App) statusLineMissing() (bool, error) {
	format, err := claudecode.StatusLine(a.Layout.agentCLIs())
	if err != nil {
		return false, nil
	}
	installed, err := statusline.Installed(format)
	return err == nil && !installed, err
}
