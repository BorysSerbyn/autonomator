package cli

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/spf13/cobra"
)

func hookView(cmd *cobra.Command, a *engine.App, status *runstatus.Status, x *engine.Hook) engine.HookView {
	if _, err := a.RunConfig(x); err != nil && !wantsJSON(cmd) {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: %v\n", x.Name(), err)
	}
	return x.View(a, status, time.Now())
}

type Change struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Enabled *bool  `json:"enabled,omitempty" desc:"Enabled is whether it runs (on its schedule, on its events) after the\nchange: what's added starts off; absent for deletes."`
}

func (v *Change) qualify(o origin) {
	o.of(&v.Name)
	v.Path = ""
}

func (o origin) actions(name string, actions engine.Actions) engine.Actions {
	var kept engine.Actions
	for _, a := range actions {
		at := slices.Index(a.Command, name)
		if o.State != runstatus.RemoteConnected || at < 0 || !slices.Contains(remote.Commands(o.ReadOnly), strings.Join(a.Command[:at], " ")) {
			continue
		}
		a.Command = slices.Clone(a.Command)
		a.Command[at] = remote.Join(o.Remote, name)
		kept = append(kept, a)
	}
	return kept
}

func rowName(name string, state runstatus.RemoteState) string {
	if state != "" && state != runstatus.RemoteConnected {
		return name + " (last seen)"
	}
	return name
}

func permissionStateText(s permissions.Status) string {
	switch s {
	case permissions.Granted:
		return "granted"
	case permissions.Missing:
		return "not allowed"
	case permissions.Unknown:
		return "can't be checked"
	case permissions.Unsupported:
		return "not checked on this OS"
	default:
		return "not checked yet (the scheduler checks it)"
	}
}

func eachRunText(eachRun, window string) string {
	if eachRun == settings.EachRunStandsAlone {
		return "stands on its own (gaps within " + window + ")"
	}
	return "replaces the last"
}

func writeTable(w io.Writer, rows [][]string) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	return tw.Flush()
}

func kindCell(kind string) string { return cmp.Or(kind, "llm") }

func lastRunCell(l *runstatus.Run) string {
	if l == nil {
		return "-"
	}
	return fmt.Sprintf("%s %s", l.Outcome, l.StartedAt.Local().Format("Mon Jan 2 15:04"))
}
