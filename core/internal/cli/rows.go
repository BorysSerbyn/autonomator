package cli

import (
	"cmp"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/signin"
)

type rowFacts struct {
	rd          engine.Readiness
	entry       runstatus.Routine
	permissions []engine.PermissionNeed
	program     *ProgramInfo
	trusted     bool
	untrusted   string
	turnOn      bool
}

func factsOf(cmd *cobra.Command, a *engine.App, status *runstatus.Status, x *engine.Hook) rowFacts {
	f := rowFacts{rd: a.Assess(x), entry: status.Entry(x.Name()), permissions: a.Permissions(x), turnOn: a.NeedsTurnOn(x)}
	if f.rd.ConfigErr != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: %v\n", x.Name(), f.rd.ConfigErr)
	} else if f.rd.TrustErr == nil {
		f.trusted, f.untrusted = f.rd.Untrusted == "", f.rd.Untrusted
	}
	if p := x.Program(); p != nil {
		f.program = programInfo(a, *p)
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

type ProgramInfo struct {
	Executable string          `json:"executable" desc:"Executable is the app's copy, the one that runs."`
	Checksum   string          `json:"checksum,omitempty" desc:"Checksum is the executable's SHA-256 (trust is keyed to it)."`
	Args       []string        `json:"args"`
	Writes     bool            `json:"writes" desc:"Writes is whether it can change anything: a dry run passes it\n--dry-run; one that doesn't write runs as it is."`
	Secrets    []ProgramSecret `json:"secrets"`
}

type ProgramSecret struct {
	Name   string `json:"name"`
	Env    string `json:"env" desc:"Env is the environment variable it's passed as."`
	Stored bool   `json:"stored"`
}

func programInfo(a *engine.App, p programs.Program) *ProgramInfo {
	info := &ProgramInfo{Executable: p.Executable, Args: p.Args, Writes: p.Writes, Secrets: []ProgramSecret{}}
	if info.Args == nil {
		info.Args = []string{}
	}
	info.Checksum, _ = programs.Checksum(p.Executable)
	for _, s := range p.Secrets {
		_, stored, _ := signin.Stored(a.Plugins.Secrets, signin.Secret{Key: engine.SecretKey(p.Kind, p.Name, s.Name)})
		info.Secrets = append(info.Secrets, ProgramSecret{Name: s.Name, Env: s.Env, Stored: stored})
	}
	return info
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
