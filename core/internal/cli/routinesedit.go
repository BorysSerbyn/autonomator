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

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"
	"github.com/spf13/cobra"
)

func newClockShowCmd(g group) *cobra.Command {
	cmd := (&cobra.Command{
		Use:         "show <" + vocabulary.Noun + ">",
		Short:       "Show an " + vocabulary.Noun + ": its file, what sets it off, its effective settings and last run",
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			d, err := remoteOr(cmd, a, args, func() (engine.HookView, error) {
				x, err := g.find(a, args[0])
				if err != nil {
					return engine.HookView{}, err
				}
				status, err := a.RunStatus()
				if err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: can't read run status: %v\n", err)
				}
				d := hookView(cmd, a, status, x)
				d.Source, d.GapList = x.Source(), gapList(cmd, a, x)
				return d, nil
			})
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), d)
			}
			printHook(cmd.OutOrStdout(), d)
			return nil
		}),
	})
	jsonFlag(cmd.Flags(), engine.HookView{})
	return served(forwarded(cmd), true)
}

func printHook(out io.Writer, d engine.HookView) {
	fmt.Fprintf(out, "%s (%s)\n", d.Name, d.Path)
	if d.On != nil {
		fmt.Fprintf(out, "  runs      %s\n", d.When)
	}
	fmt.Fprintf(out, "  enabled   %v\n  trusted   %v\n", d.Enabled, d.Trusted)
	if d.Untrusted != "" {
		fmt.Fprintf(out, "            %s\n", d.Untrusted)
	}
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
	for _, p := range d.Problems {
		if !p.Untrusted {
			fmt.Fprintf(out, "  problem   %s\n", p.Text)
		}
	}
	if l := d.LastRun; l != nil {
		fmt.Fprintf(out, "  last run  %s\n", lastRunCell(l))
	}
	printGaps(out, d.GapList)
	fmt.Fprintf(out, "\n%s", d.Source)
}

type sourceFlags struct{ from, source string }

func (f *sourceFlags) add(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.from, "from", "", "read the "+vocabulary.Noun+"'s file from this path (- for stdin); a program's description file, from its path")
	cmd.Flags().StringVar(&f.source, "source", "", "the "+vocabulary.Noun+" file's content (frontmatter and prompt)")
	hideFromMCP(cmd, "from")
	_ = cmd.Flags().SetAnnotation("source", annViaStdin, []string{"from"})
}

func (f *sourceFlags) file() string {
	if f.from == "" || f.from == "-" {
		return vocabulary.Noun + ".prompt"
	}
	return f.from
}

func (f *sourceFlags) read(in io.Reader) (string, error) {
	switch {
	case (f.from == "") == (f.source == ""):
		return "", errors.New("give the " + vocabulary.Noun + "'s content: source (the file's text), or --from <path> on a terminal")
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

func newClockCreateCmd(g group) *cobra.Command {
	var src sourceFlags
	var kind string
	cmd := &cobra.Command{
		Use:     "create <" + vocabulary.Noun + ">",
		Aliases: []string{"add"},
		Short:   "Add an " + vocabulary.Noun + " (an LLM prompt or a program, from its file), validated first; it starts paused and untrusted",
		Long: "Adds an " + vocabulary.Noun + " of the kind its file is, after validating it like any " + vocabulary.Noun + " (never over an existing one); " +
			"--kind, if given, must match. Its file says what sets it off: a schedule, a stream's events (on), or neither (by hand). " +
			"It starts paused and untrusted: try it with `run <" + vocabulary.Noun + "> --dry-run` (or `" + vocabulary.Tree + " fire` for one on events), " +
			"then turn it on with `" + vocabulary.Tree + " trust <" + vocabulary.Noun + "> --resume`.\n\n" +
			"An LLM prompt: a Dotprompt file (--from <file>.prompt, or its text as --source or on stdin), written to the " +
			"prompts folder as <" + vocabulary.Noun + ">.prompt. One on a stream's events is added only from its file, in a terminal: it acts on outside data.\n\n" +
			"A program: --from is its description file (" + hooks.ProgramFile + "), and the executable it names is copied with it " +
			"into the programs folder; that copy is what runs, only once trusted, dry runs included. How to write " +
			"one: `" + product.Command + " guide " + vocabulary.Tree + "`.",
		Example: "  " + product.Command + " " + vocabulary.Tree + " create standup --from ./standup.prompt\n" +
			"  " + product.Command + " " + vocabulary.Tree + " create backup --from ./backup/" + hooks.ProgramFile,
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			program, err := isProgram(src, kind)
			if err != nil {
				return err
			}
			if program {
				if src.from == "" || src.from == "-" {
					return engine.ErrFromAFile
				}
				r, warning, err := a.Add(cmd.Context(), args[0], src.from, false)
				warn(cmd, warning)
				if err != nil {
					return err
				}
				return added(cmd, a, g, r.Name, r.Path)
			}
			source, err := src.read(cmd.InOrStdin())
			if err != nil {
				return err
			}
			r, warning, err := a.CreatePrompt(cmd.Context(), args[0], src.file(), source, false, src.source != "")
			warn(cmd, warning)
			if err != nil {
				return err
			}
			return added(cmd, a, g, r.Name, r.Path)
		}),
	}
	src.add(cmd)
	cmd.Flags().StringVar(&kind, "kind", "", "llm or program: checked against the file's (needed only for a file that's neither a .prompt nor a .yaml)")
	hideFromMCP(cmd, "kind")
	jsonFlag(cmd.Flags(), Change{})
	return cmd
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
		return false, fmt.Errorf("can't tell what %s is: give a .prompt file, a program's %s, or --kind llm|program", src.from, hooks.ProgramFile)
	case kind == "":
		return is == "program", nil
	case kind != "llm" && kind != "program":
		return false, fmt.Errorf("--kind %q: llm or program", kind)
	case is != "" && kind != is:
		return false, fmt.Errorf("--kind %s, but %s is %s", kind, cmp.Or(src.from, "the source"), map[string]string{"llm": "an LLM prompt", "program": "a program's description file"}[is])
	}
	return kind == "program", nil
}

func added(cmd *cobra.Command, a *engine.App, g group, name, path string) error {
	off := false
	text := fmt.Sprintf("Added %s (%s), paused and not trusted.", name, path)
	if x, err := g.find(a, name); err == nil {
		text = a.AddedText(x, path)
	}
	return emit(cmd, Change{Name: name, Path: path, Enabled: &off}, text)
}

func warn(cmd *cobra.Command, warning string) {
	if warning != "" {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", warning)
	}
}

func newClockUpdateCmd(g group) *cobra.Command {
	var src sourceFlags
	cmd := &cobra.Command{
		Use:   "update <" + vocabulary.Noun + ">",
		Short: "Replace an " + vocabulary.Noun + "'s file, validated first (its settings are kept)",
		Long: "Replaces the " + vocabulary.Noun + "'s file after validating it like any " + vocabulary.Noun + ". Its settings are kept; changing what it " +
			"can reach, its program or what sets it off takes its trust away. A prompt not on a stream's events takes " +
			"its new text as --source or on stdin; anything else comes from its file's path (--from), in a terminal, as " +
			"`" + vocabulary.Tree + " create` takes it: a program's executable is copied again. How to write one: `" + product.Command +
			" guide " + vocabulary.Tree + "`.",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			var err error
			var warning, path string
			if src.from != "" && src.from != "-" && strings.ToLower(filepath.Ext(src.from)) != prompts.Ext {
				var r hooks.Hook
				r, warning, err = a.Add(cmd.Context(), name, src.from, true)
				path = r.Path
			} else {
				var source string
				if source, err = src.read(cmd.InOrStdin()); err != nil {
					return err
				}
				var r hooks.Hook
				r, warning, err = a.CreatePrompt(cmd.Context(), name, src.file(), source, true, src.source != "")
				path = r.Path
			}
			warn(cmd, warning)
			if err != nil {
				return err
			}
			out := Change{Name: name, Path: path}
			text := fmt.Sprintf("Updated %s (%s).", name, path)
			if x, err := g.find(a, name); err == nil {
				if c, err := a.RunConfig(x); err == nil {
					out.Enabled = &c.Enabled
					text = fmt.Sprintf("Updated %s (%s); enabled: %v.", name, path, c.Enabled)
				}
				if why, err := a.Untrusted(x); err == nil && why != "" {
					text += " It isn't trusted: " + why
				}
			}
			return emit(cmd, out, text)
		}),
	}
	src.add(cmd)
	jsonFlag(cmd.Flags(), Change{})
	return cmd
}

func newClockDeleteCmd(g group) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <" + vocabulary.Noun + ">",
		Short: "Delete an " + vocabulary.Noun + ": its file, settings, trust, secrets and memories (its run history, and a program's data folder, are kept)",
		Args:  cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			x, err := g.find(a, args[0])
			if err != nil {
				return err
			}
			d, err := a.Delete(x.Store(), args[0])
			if err != nil {
				return err
			}
			return emit(cmd, Change{Name: args[0], Path: d.Path}, d.Text)
		}),
	}
	jsonFlag(cmd.Flags(), Change{})
	return cmd
}

func newClockCheckCmd() *cobra.Command {
	var kind string
	cmd := &cobra.Command{
		Use:   "check [<" + vocabulary.Noun + ">]",
		Short: "Check " + vocabulary.Tree + " would run: file, settings, servers connect, allowlisted tools exist",
		Long: "Without calling the model or any tool: parses each " + vocabulary.Noun + " file, resolves its settings (required " +
			"parameters set, folder exists), checks every server it uses is provided, connects to its servers and " +
			"confirms each allowlisted tool is offered by exactly one of them, as a run would, checks the servers " +
			"its plugins reach are signed in, and checks its model's provider is set up (a model on an OpenAI-compatible API: the server is asked for " +
			"its models). A program: its description file and settings, and its secrets stored. Without an " + vocabulary.Noun + ", " +
			"it checks every " + vocabulary.Noun + " (--kind llm or program: only that kind). Fails if any " + vocabulary.Noun + " has a problem.",
		Annotations: readOnly(),
		Args:        cobra.MaximumNArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			var rows []engine.HookView
			broken := func(name, why string) {
				rows = append(rows, engine.HookView{Entry: runstatus.Entry{Name: name, Problems: []runstatus.Problem{{Text: why}}}})
			}
			status, _ := a.RunStatus()
			if len(args) == 1 {
				x, err := autos.find(a, args[0])
				if err != nil {
					broken(args[0], err.Error())
				} else {
					rows = append(rows, x.CheckedView(cmd.Context(), a, status, time.Now()))
				}
			} else {
				called, err := calledOf(kind)
				if err != nil {
					return err
				}
				all, bad, err := autos.all(a)
				if err != nil {
					return err
				}
				all = slices.DeleteFunc(all, func(x *engine.Hook) bool { return called != "" && x.Called() != called })
				for _, b := range bad {
					broken(b.Path, b.Err.Error())
				}
				for _, x := range all {
					rows = append(rows, x.CheckedView(cmd.Context(), a, status, time.Now()))
				}
			}
			return reportChecks(cmd, rows, vocabulary.Tree, func(r engine.HookView) (bool, string) {
				var warn string
				for _, w := range r.Warnings {
					warn += "\n      warning: " + w
				}
				i := slices.IndexFunc(r.Problems, func(p runstatus.Problem) bool { return !p.Untrusted })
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
	cmd.Flags().StringVar(&kind, "kind", "", "without an "+vocabulary.Noun+", only this kind: llm or program (default: both)")
	jsonFlag(cmd.Flags(), []engine.HookView{})
	return cmd
}
