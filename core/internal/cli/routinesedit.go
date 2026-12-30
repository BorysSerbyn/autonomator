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
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func newClockShowCmd(g group) *cobra.Command {
	cmd := (&cobra.Command{
		Use:         "show <" + edge.Noun + ">",
		Short:       "Show an " + edge.Noun + ": its file, what sets it off, its effective settings and last run",
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			d, err := remoteOr(cmd, client, args, func() (views.HookView, error) {
				f, err := g.shown(client, args[0])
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
	if d.LLMProviders != nil {
		printWhatItRunsOn(out, d.LLMProviders)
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
		RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, args []string) error {
			program, err := isProgram(src, kind)
			if err != nil {
				return err
			}
			if program {
				if src.from == "" || src.from == "-" {
					return engine.ErrFromAFile()
				}
				d, err := own.Add(cmd.Context(), engine.Hooks, args[0], src.from, false)
				return added(cmd, args[0], d, err)
			}
			source, err := src.read(cmd.InOrStdin())
			if err != nil {
				return err
			}
			d, err := own.CreatePrompt(cmd.Context(), args[0], src.file(), source, false)
			return added(cmd, args[0], d, err)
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

func added(cmd *cobra.Command, name string, d engine.Defined, err error) error {
	warn(cmd, d.Warning)
	if err != nil {
		return err
	}
	return emit(cmd, Change{Name: name, Path: d.Path, Enabled: &d.Enabled}, views.Say(d.Text))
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
		Long: "Replaces the " + edge.Noun + "'s file after validating it like any " + edge.Noun + ". Its settings, memories, " +
			"secrets and data folder are kept, whatever now sets it off; changing what it can reach, its program or what sets it off takes its trust away. A prompt takes " +
			"its new text as --source or on stdin; a program comes from its file's path (--from), as " +
			"`" + edge.Tree + " create` takes it: a program's executable is copied again. How to write one: `" + product.Command +
			" guide " + edge.Tree + "`.",
		Args: cobra.ExactArgs(1),
		RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, args []string) error {
			name := args[0]
			if err := g.check(own.Client, name); err != nil {
				return err
			}
			var d engine.Defined
			var err error
			if src.from != "" && src.from != "-" && strings.ToLower(filepath.Ext(src.from)) != prompts.Ext {
				d, err = own.Add(cmd.Context(), engine.Hooks, name, src.from, true)
			} else {
				var source string
				if source, err = src.read(cmd.InOrStdin()); err != nil {
					return err
				}
				d, err = own.CreatePrompt(cmd.Context(), name, src.file(), source, true)
			}
			warn(cmd, d.Warning)
			if err != nil {
				return err
			}
			text := fmt.Sprintf("Updated %s (%s); enabled: %v.", name, d.Path, d.Enabled) + untrustedNow(d)
			return emit(cmd, Change{Name: name, Path: d.Path, Enabled: &d.Enabled}, text)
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
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			if err := g.check(client, args[0]); err != nil {
				return err
			}
			d, err := client.Delete(engine.Hooks, args[0])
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
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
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
				installed, err := client.ListHooks(runstatus.Whose{Own: true})
				if err != nil {
					return err
				}
				for _, b := range installed.Broken {
					broken(b.Path, views.Say(b.Why))
				}
				for _, f := range installed.Rows {
					if called == "" || f.Called == called {
						all = append(all, f.Name)
					}
				}
			}
			checked, err := checkedViews(cmd, client, all)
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

func checkedViews(cmd *cobra.Command, client *engine.Client, names []string) ([]views.HookView, error) {
	if len(names) == 0 {
		return nil, nil
	}
	facts, err := client.CheckedHookViews(cmd.Context(), names...)
	return hookViews(facts), err
}

func ownTrust(v views.HookView, p runstatus.Reason) bool { return p.Setup && p.Hook == v.Name }

func untrustedNow(d engine.Defined) string {
	if d.Untrusted.IsZero() {
		return ""
	}
	return " It isn't trusted: " + views.Say(d.Untrusted)
}

func printWhatItRunsOn(out io.Writer, l *views.LLMProvidersView) {
	fmt.Fprintf(out, "  providers %s\n", l.About)
	runs := slices.ContainsFunc(l.List, func(p views.LLMProviderRow) bool { return p.RunsOn })
	for i, p := range l.List {
		fmt.Fprintf(out, "    %d. %s", i+1, p.Text)
		if note := cmp.Or(p.RunsOnText, p.Skipped); note != "" {
			fmt.Fprintf(out, " (%s)", note)
		}
		fmt.Fprintln(out)
		if !runs {
			fmt.Fprintf(out, "       %s\n", p.SkippedFix)
		}
		if !p.RunsOn {
			fmt.Fprint(out, problemsUnder(p.CantDo))
		}
		fmt.Fprint(out, problemsUnder(p.Problems))
	}
}

func problemsUnder(ps []views.SetupProblem) (lines string) {
	for _, p := range ps {
		lines += "       " + p.Text + "\n"
		if p.Fix != "" {
			lines += "       " + p.Fix + "\n"
		}
	}
	return lines
}

func newRunsOnCmd() *cobra.Command {
	var model, effort string
	var moveUp, moveDown, remove bool
	cmd := &cobra.Command{
		Use:   "provider <name> <provider>",
		Short: "Add a provider to those a prompt can run on, or change what its list says of one",
		Long: "It runs on the first on its list that's set up and enabled. One that isn't on the list yet is added at its end. The list becomes your own then, in place of its file's: `" +
			product.Command + " settings reset " + automations.Key("<name>", settings.LLMProvidersField) + "` brings that one back.",
		Example: "  " + product.Command + " " + edge.Tree + " provider standup codex --effort high\n" +
			"  " + product.Command + " " + edge.Tree + " provider standup codex --move-up\n" +
			"  " + product.Command + " " + edge.Tree + " provider standup codex --remove",
		Args: cobra.ExactArgs(2),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			change := settings.LLMProviderChange{Provider: args[1], Remove: remove}
			for flag, to := range map[string]**string{"model": &change.Model, "effort": &change.Effort} {
				if cmd.Flags().Changed(flag) {
					value, _ := cmd.Flags().GetString(flag)
					*to = &value
				}
			}
			switch {
			case moveUp:
				change.By = -1
			case moveDown:
				change.By = 1
			}
			if err := client.ListLLMProvider(args[0], change); err != nil {
				return err
			}
			is, err := client.ShownHook(args[0])
			if err != nil {
				return err
			}
			shown := views.Hook(is, time.Now()).LLMProviders
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), shown)
			}
			printWhatItRunsOn(cmd.OutOrStdout(), shown)
			return nil
		}),
	}
	cmd.Flags().StringVar(&model, "model", "", "the model it runs on there (empty: the provider's default)")
	cmd.Flags().StringVar(&effort, "effort", "", "how hard the model thinks (empty: its default)")
	cmd.Flags().BoolVar(&moveUp, "move-up", false, "try it before the one above it")
	cmd.Flags().BoolVar(&moveDown, "move-down", false, "try it after the one below it")
	cmd.Flags().BoolVar(&remove, "remove", false, "take it off the list")
	cmd.MarkFlagsMutuallyExclusive("move-up", "move-down", "remove")
	jsonFlag(cmd.Flags(), views.LLMProvidersView{})
	return cmd
}
