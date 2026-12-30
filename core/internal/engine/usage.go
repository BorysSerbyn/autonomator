package engine

import (
	"cmp"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type statusLineSaw struct{ usage.Windows }

func (c *statusLineSaw) apply(g *graph) error {
	n := g.provider(claudecode.Name)
	if n == nil {
		return nil
	}
	return n.seen.holds(n.seen.Load().OrNone().OrLater(c.SeenAt(time.Now())))
}

func (o *CommandsOwn) StatusLineSees(in []byte, carried string) (mine string, told func()) {
	told = func() {}
	protocol, err := claudecode.ForStatusLine(in)
	if err != nil {
		protocol = claudecode.Protocols.Oldest()
	} else if sees, err := protocol.StatusLineUsage(in); err == nil && sees != (usage.Windows{}) {
		told = o.tells(&statusLineSaw{sees})
	}
	format, err := protocol.StatusLine()
	if err != nil {
		return "", told
	}
	return cmp.Or(format.Carried(carried), o.Layout.formerStatusLine(format)), told
}

type StatusLineOutput struct {
	Installed bool   `json:"installed" desc:"Installed is whether Claude Code's status line runs the app's command."`
	Wraps     string `json:"wraps,omitempty" desc:"Wraps is the status line command of mine the app runs (empty: none)."`
}

func (o *CommandsOwn) SetStatusLine(command string) (out StatusLineOutput, err error) {
	format, err := claudecode.StatusLine(llm.Env{})
	if err != nil {
		return out, err
	}
	if command == "" {
		err = o.UninstallStatusLine()
	} else if err = o.Layout.statusLineCarriesMine(); err == nil {
		if err = statusline.Install(format, command); err == nil {
			err = o.Layout.forgetFormerStatusLine()
		}
	}
	if err != nil {
		return out, err
	}
	o.asksToCheck(Providers.node(claudecode.Name))
	out.Installed, _ = statusline.Installed(format)
	out.Wraps = format.WrappedNow()
	return out, nil
}

func (o *CommandsOwn) UninstallStatusLine() error {
	if err := o.Layout.statusLineCarriesMine(); err != nil {
		return err
	}
	return claudecode.UninstallStatusLine(llm.Env{})
}

func statusLineMissing(e llm.Env) (bool, error) {
	format, err := claudecode.StatusLine(e)
	if err != nil {
		return false, nil
	}
	installed, err := statusline.Installed(format)
	return err == nil && !installed, err
}
