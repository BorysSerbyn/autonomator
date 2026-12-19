package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/spf13/cobra"
)

func hookViews(cmd *cobra.Command, a *engine.App, xs ...*engine.Automation) ([]views.HookView, error) {
	names := make([]string, len(xs))
	for i, x := range xs {
		names[i] = x.Name()
		warnUnconfigured(cmd, a, x)
	}
	if len(xs) == 0 {
		return []views.HookView{}, nil
	}
	facts, err := a.HookViews(names...)
	out := make([]views.HookView, len(facts))
	for i, f := range facts {
		out[i] = views.Hook(f, time.Now())
	}
	return out, err
}

func shownHook(cmd *cobra.Command, a *engine.App, x *engine.Automation) (views.HookView, error) {
	warnUnconfigured(cmd, a, x)
	f, err := a.ShownHook(x.Name())
	return views.Hook(f, time.Now()), err
}

func warnUnconfigured(cmd *cobra.Command, a *engine.App, x *engine.Automation) {
	if _, err := a.RunConfig(x); err != nil && !wantsJSON(cmd) {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: %v\n", x.Name(), err)
	}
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

func (o origin) actions(name string, actions views.Actions) views.Actions {
	var kept views.Actions
	for _, a := range actions {
		at := slices.Index(a.Command, name)
		if o.State != runstatus.RemoteConnected || at < 0 || !slices.Contains(o.served, strings.Join(a.Command[:at], " ")) || a.Review || a.Name == "review" || a.Name == "turn-on" {
			continue
		}
		a.Command = slices.Clone(a.Command)
		a.Command[at] = remote.Join(o.Name, name)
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

func writeTable(w io.Writer, rows [][]string) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	return tw.Flush()
}

func lastRunCell(l *runstatus.Run) string {
	if l == nil {
		return "-"
	}
	return fmt.Sprintf("%s %s", l.Outcome, l.StartedAt.Local().Format("Mon Jan 2 15:04"))
}
