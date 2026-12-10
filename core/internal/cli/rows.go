package cli

import (
	"cmp"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func factsOf(cmd *cobra.Command, a *engine.App, status *runstatus.Status, x *engine.Hook) engine.Facts {
	f := a.Facts(x, status)
	if f.Readiness.ConfigErr != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: %v\n", x.Name(), f.Readiness.ConfigErr)
	}
	return f
}

type RoutineChange struct {
	Routine string `json:"routine"`
	Kind    string `json:"kind,omitempty" jsonschema:"enum=llm,enum=program" desc:"Kind is program for a program; absent for an LLM routine (llm)."`
	Path    string `json:"path"`
	Enabled *bool  `json:"enabled,omitempty" desc:"Enabled is whether the routine runs on its schedule after the change\n(created routines start disabled; absent for deletes)."`
	Hook    bool   `json:"hook,omitempty" desc:"Hook is true when the change is to a hook (paused or resumed by name)."`
}

func eachRunOf(c engine.RunConfig) (eachRun, window string) {
	if !c.StandsAlone {
		return settings.EachRunSupersedes, ""
	}
	return settings.EachRunStandsAlone, settings.DurationText(c.CatchUpWindow)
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

func kindCell(kind string) string { return cmp.Or(kind, string(engine.KindLLM)) }

func lastRunCell(l *runstatus.Run) string {
	if l == nil {
		return "-"
	}
	return fmt.Sprintf("%s %s", l.Outcome, l.StartedAt.Local().Format("Mon Jan 2 15:04"))
}
