package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func newClockShowCmd(g group) *cobra.Command {
	cmd := (&cobra.Command{
		Use:         "show <" + edge.Noun + ">",
		Short:       "Show an " + edge.Noun + ": its file, what sets it off, its effective settings and last run",
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			d, err := remoteOr(cmd, a, args, func() (views.HookView, error) {
				f, err := g.shown(a, args[0])
				if err != nil {
					return views.HookView{}, err
				}
				return views.Hook(f, time.Now()), nil
			})
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), d)
			}
			warnOf(cmd, d)
			printHook(cmd.OutOrStdout(), d)
			return nil
		}),
	})
	jsonFlag(cmd.Flags(), views.HookView{})
	return mcpTool(served(forwarded(cmd), true))
}

func printHook(out io.Writer, d views.HookView) {
	fmt.Fprintf(out, "%s (%s)\n", d.Name, d.Path)
	if d.On != nil {
		fmt.Fprintf(out, "  runs      %s\n", d.When)
	}
	if d.PingURL != "" {
		fmt.Fprintf(out, "  pinged at %s (%s passes on the job's exit code)\n", d.PingURL, d.PingURL+"?fail=$?")
	}
	fmt.Fprintf(out, "  enabled   %v\n  trusted   %v\n", d.Enabled, d.Trusted)
	switch {
	case d.Schedule != "":
		fmt.Fprintf(out, "  schedule  %s (staleness %s)\n", d.Schedule, d.Staleness)
	case d.Staleness != "":
		fmt.Fprintf(out, "  staleness %s\n", d.Staleness)
	}
	fmt.Fprintf(out, "  timeout   %s\n", d.Timeout)
	if d.Rate > 0 {
		fmt.Fprintf(out, "  rate      %d an hour\n", d.Rate)
	}
	fmt.Fprintf(out, "  each run  %s\n", d.EachRunText)
	if d.Effort != "" {
		fmt.Fprintf(out, "  effort    %s\n", d.Effort)
	}
	if p := d.Program; p != nil {
		fmt.Fprintf(out, "  program   %s (writes: %v)\n", p.Executable, p.Writes)
	}
	fmt.Fprint(out, problemLines(d.Problems))
	if l := d.LastRun; l != nil {
		fmt.Fprintf(out, "  last run  %s\n", lastRunCell(l))
	}
	printGaps(out, d.GapList)
	fmt.Fprintf(out, "\n%s", d.Source)
}

type sourceFlags struct{ from, source string }

func (f *sourceFlags) add(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.from, "from", "", "read the "+edge.Noun+"'s file from this path (- for stdin); a program's description file, from its path")
	cmd.Flags().StringVar(&f.source, "source", "", "the "+edge.Noun+" file's content (frontmatter and prompt)")
	_ = cmd.Flags().SetAnnotation("source", annViaStdin, []string{"from"})
}

func (f *sourceFlags) file() string {
	if f.from == "" || f.from == "-" {
		return edge.Noun + ".prompt"
	}
	return f.from
}

func (f *sourceFlags) read(in io.Reader) (string, error) {
	switch {
	case (f.from == "") == (f.source == ""):
		return "", errors.New("give the " + edge.Noun + "'s content: source (the file's text), or --from <path>")
	case f.source != "":
		return f.source, nil
	case f.from == "-":
		b, err := io.ReadAll(in)
		return string(b), err
	default:
		b, err := os.ReadFile(f.from)
		return string(b), err
	}
}

func newClockCreateCmd() *cobra.Command {
	var src sourceFlags
	var kind string
	cmd := &cobra.Command{
		Use:     "create <" + edge.Noun + ">",
		Aliases: []string{"add"},
		Short:   "Add an " + edge.Noun + " (an LLM prompt or a program, from its file), validated first; it starts paused and untrusted",
		Long: "Adds an " + edge.Noun + " of the kind its file is, after validating it like any " + edge.Noun + " (never over an existing one); " +
			"--kind, if given, must match. Its file says what sets it off: a schedule, a stream's events (on), or neither (by hand). " +
			"It starts paused and untrusted: try it with `run <" + edge.Noun + "> --dry-run` (or `" + edge.Tree + " fire` for one on events), " +
			"then turn it on with `" + edge.Tree + " trust <" + edge.Noun + "> --resume`.\n\n" +
			"An LLM prompt: a Dotprompt file (--from <file>.prompt, or its text as --source or on stdin), written to the " +
			"prompts folder as <" + edge.Noun + ">.prompt.\n\n" +
			"A program: --from is its description file (" + automations.ProgramFile + "), and the executable it names is copied with it " +
			"into the programs folder; that copy is what runs, only once trusted, dry runs included. How to write " +
			"one: `" + product.Command + " guide " + edge.Tree + "`.",
		Example: "  " + product.Command + " " + edge.Tree + " create standup --from ./standup.prompt\n" +
			"  " + product.Command + " " + edge.Tree + " create backup --from ./backup/" + automations.ProgramFile,
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			program, err := isProgram(src, kind)
			if err != nil {
				return err
			}
			if program {
				if src.from == "" || src.from == "-" {
					return engine.ErrFromAFile()
				}
				path, warning, err := a.Add(cmd.Context(), store.Writers(), args[0], src.from, false)
				warn(cmd, warning)
				if err != nil {
					return err
				}
				return added(cmd, a, args[0], path)
			}
			source, err := src.read(cmd.InOrStdin())
			if err != nil {
				return err
			}
			path, warning, err := a.CreatePrompt(cmd.Context(), store.Writers(), args[0], src.file(), source, false)
			warn(cmd, warning)
			if err != nil {
				return err
			}
			return added(cmd, a, args[0], path)
		}),
	}
	src.add(cmd)
	cmd.Flags().StringVar(&kind, "kind", "", "llm or program: checked against the file's (needed only for a file that's neither a .prompt nor a .yaml)")
	hideFromTools(cmd, "kind")
	jsonFlag(cmd.Flags(), Change{})
	return mcpTool(cmd)
}

func isProgram(src sourceFlags, kind string) (bool, error) {
	var is string
	switch ext := strings.ToLower(filepath.Ext(src.from)); {
	case src.from == "" || src.from == "-" || ext == prompts.Ext:
		is = "llm"
	case ext == ".yaml" || ext == ".yml":
		is = "program"
	}
	switch {
	case kind == "" && is == "":
		return false, fmt.Errorf("can't tell what %s is: give a .prompt file, a program's %s, or --kind llm|program", src.from, automations.ProgramFile)
	case kind == "":
		return is == "program", nil
	case kind != "llm" && kind != "program":
		return false, fmt.Errorf("--kind %q: llm or program", kind)
	case is != "" && kind != is:
		return false, fmt.Errorf("--kind %s, but %s is %s", kind, cmp.Or(src.from, "the source"), map[string]string{"llm": "an LLM prompt", "program": "a program's description file"}[is])
	}
	return kind == "program", nil
}

func added(cmd *cobra.Command, a *engine.App, name, path string) error {
	off := false
	return emit(cmd, Change{Name: name, Path: path, Enabled: &off}, views.Say(a.AddedText(name, path)))
}

func warn(cmd *cobra.Command, warning said.Text) {
	if !warning.IsZero() {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", views.Say(warning))
	}
}

func newClockUpdateCmd(g group) *cobra.Command {
	var src sourceFlags
	cmd := &cobra.Command{
		Use:   "update <" + edge.Noun + ">",
		Short: "Replace an " + edge.Noun + "'s file, validated first (its settings are kept)",
		Long: "Replaces the " + edge.Noun + "'s file after validating it like any " + edge.Noun + ". Its settings are kept; changing what it " +
			"can reach, its program or what sets it off takes its trust away. A prompt takes " +
			"its new text as --source or on stdin; a program comes from its file's path (--from), as " +
			"`" + edge.Tree + " create` takes it: a program's executable is copied again. How to write one: `" + product.Command +
			" guide " + edge.Tree + "`.",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			var err error
			var warning said.Text
			var path string
			if src.from != "" && src.from != "-" && strings.ToLower(filepath.Ext(src.from)) != prompts.Ext {
				path, warning, err = a.Add(cmd.Context(), store.Writers(), name, src.from, true)
			} else {
				var source string
				if source, err = src.read(cmd.InOrStdin()); err != nil {
					return err
				}
				path, warning, err = a.CreatePrompt(cmd.Context(), store.Writers(), name, src.file(), source, true)
			}
			warn(cmd, warning)
			if err != nil {
				return err
			}
			out := Change{Name: name, Path: path}
			text := fmt.Sprintf("Updated %s (%s).", name, path)
			if x, err := g.find(a, name); err == nil {
				for _, w := range a.LeftBehind(name) {
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", w)
				}
				if on, err := a.Enabled(x); err == nil {
					out.Enabled = &on
					text = fmt.Sprintf("Updated %s (%s); enabled: %v.", name, path, on)
				}
				if why, err := untrustedNow(a, x); err == nil && !why.IsZero() {
					text += " It isn't trusted: " + views.Say(why)
				}
			}
			return emit(cmd, out, text)
		}),
	}
	src.add(cmd)
	jsonFlag(cmd.Flags(), Change{})
	return mcpTool(cmd)
}

func newClockDeleteCmd(g group) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <" + edge.Noun + ">",
		Short: "Delete an " + edge.Noun + ": its file, settings, trust, secrets and memories",
		Long:  "Deletes an " + edge.Noun + ": its file, settings, trust, secrets and memories. Its run history, and a program's data folder, are kept.",
		Args:  cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			x, err := g.find(a, args[0])
			if err != nil {
				return err
			}
			d, err := a.Delete(store.Writers(), x.Store(), args[0])
			if err != nil {
				return err
			}
			return emit(cmd, Change{Name: args[0], Path: d.Path}, views.Say(d.Text))
		}),
	}
	jsonFlag(cmd.Flags(), Change{})
	return mcpTool(cmd)
}

func newClockCheckCmd() *cobra.Command {
	var kind string
	cmd := &cobra.Command{
		Use:   "check [<" + edge.Noun + ">]",
		Short: "Check " + edge.Tree + " would run: file, settings, servers connect, allowlisted tools exist",
		Long: "Without calling the model or any tool: parses each " + edge.Noun + " file, resolves its settings (required " +
			"parameters set, folder exists), checks every server it uses is provided, connects to its servers and " +
			"confirms each allowlisted tool is offered by exactly one of them, as a run would, checks the servers " +
			"its plugins reach are signed in, and checks its model's provider is set up (a model on an OpenAI-compatible API: the server is asked for " +
			"its models). A program: its description file and settings, and its secrets stored. Without an " + edge.Noun + ", " +
			"it checks every " + edge.Noun + " (--kind llm or program: only that kind). Fails if any " + edge.Noun + " has a problem.",
		Annotations: readOnly(),
		Args:        cobra.MaximumNArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			var rows []views.HookView
			broken := func(name, why string) {
				rows = append(rows, views.HookView{Entry: runstatus.Entry{Name: name, Problems: []runstatus.Reason{{Text: why, Health: runstatus.HealthError}}}})
			}
			var all []string
			if len(args) == 1 {
				all = append(all, args[0])
			} else {
				called, err := calledOf(kind)
				if err != nil {
					return err
				}
				var bad []installation.Broken
				if all, bad, err = autos.all(a); err != nil {
					return err
				}
				for _, b := range bad {
					broken(b.Path, b.Err.Error())
				}
				checked, err := hookViews(a, all...)
				if err != nil {
					return err
				}
				all = nil
				for _, v := range checked {
					if called == "" || v.Called == called {
						all = append(all, v.Name)
					}
				}
			}
			checked, err := checkedViews(cmd, a, all)
			if err != nil && len(args) == 1 {
				broken(args[0], err.Error())
			} else if err != nil {
				return err
			}
			rows = append(rows, checked...)
			return reportChecks(cmd, rows, edge.Tree, func(r views.HookView) (bool, string) {
				var warn string
				for _, w := range r.Warnings {
					warn += "\n      warning: " + w
				}
				for _, p := range r.Problems {
					if p.Health != runstatus.HealthError {
						warn += "\n      warning: " + p.Text
					}
				}
				i := slices.IndexFunc(r.Problems, func(p runstatus.Reason) bool { return p.Health == runstatus.HealthError && !ownTrust(r, p) })
				switch {
				case i < 0 && r.Program != nil:
					return true, fmt.Sprintf("ok    %s (program)%s", r.Name, warn)
				case i < 0:
					return true, fmt.Sprintf("ok    %s (%d tools)%s", r.Name, len(r.CheckedTools), warn)
				}
				return false, fmt.Sprintf("FAIL  %s: %s%s", r.Name, r.Problems[i].Text, warn)
			})
		}),
	}
	cmd.Flags().StringVar(&kind, "kind", "", "without an "+edge.Noun+", only this kind: llm or program (default: both)")
	jsonFlag(cmd.Flags(), []views.HookView{})
	return cmd
}

func checkedViews(cmd *cobra.Command, a *engine.App, names []string) ([]views.HookView, error) {
	if len(names) == 0 {
		return nil, nil
	}
	facts, err := a.CheckedHookViews(cmd.Context(), names...)
	out := make([]views.HookView, len(facts))
	for i, f := range facts {
		out[i] = views.Hook(f, time.Now())
	}
	return out, err
}

func ownTrust(v views.HookView, p runstatus.Reason) bool { return p.Setup && p.Hook == v.Name }

func untrustedNow(a *engine.App, x engine.Installation) (said.Text, error) {
	if err := a.Changed(); err != nil {
		return said.Text{}, err
	}
	return a.Untrusted(x)
}
