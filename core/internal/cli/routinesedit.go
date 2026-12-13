package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func newClockShowCmd(g group) *cobra.Command {
	cmd := g.adapt(&cobra.Command{
		Use:         "show <" + vocabulary.ClockNoun + ">",
		Short:       "Show a " + vocabulary.ClockNoun + ": its file, what sets it off, its effective settings and last run",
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
	fmt.Fprintf(out, "%s (%s)\n  runs      %s\n  enabled   %v\n  trusted   %v\n", d.Name, d.Path, d.When, d.Enabled, d.Trusted)
	if d.Untrusted != "" {
		fmt.Fprintf(out, "            %s\n", d.Untrusted)
	}
	if d.Staleness != "" {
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
		fmt.Fprintf(out, "  problem   %s\n", p.Text)
	}
	if l := d.LastRun; l != nil {
		fmt.Fprintf(out, "  last run  %s\n", lastRunCell(l))
	}
	printGaps(out, d.GapList)
	fmt.Fprintf(out, "\n%s", d.Source)
}

type sourceFlags struct{ from, source string }

func (f *sourceFlags) add(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.from, "from", "", "read the prompt from this file (- for stdin)")
	cmd.Flags().StringVar(&f.source, "source", "", "the prompt's text (frontmatter and prompt)")
	hideFromMCP(cmd, "from")
	_ = cmd.Flags().SetAnnotation("source", annViaStdin, []string{"from"})
}

func (f *sourceFlags) file() string {
	if f.from == "" || f.from == "-" {
		return vocabulary.ClockNoun + ".prompt"
	}
	return f.from
}

func (f *sourceFlags) read(in io.Reader) (string, error) {
	switch {
	case (f.from == "") == (f.source == ""):
		return "", errors.New("give the prompt: source (the file's text), or --from <path> on a terminal")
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
	cmd := g.adapt(&cobra.Command{
		Use:   "create <" + vocabulary.ClockNoun + ">",
		Short: "Add a prompt " + vocabulary.ClockNoun + " from its text, validated first; it starts paused and untrusted",
		Long: "Adds an LLM prompt (a Dotprompt file: --from <file>.prompt, or its text as --source or on stdin) as the " +
			vocabulary.ClockNoun + "'s " + vocabulary.ClockNoun + ".prompt in its folder, after validating it like any " + vocabulary.ClockNoun + ", never over an existing one. It " +
			"runs on its schedule (autonomator.schedule) or by hand; one on a stream's events is yours to add, from its " +
			"file in a terminal (`" + vocabulary.ClockNouns + " add`), as is a program. It starts paused and untrusted: try it with `run " +
			"<" + vocabulary.ClockNoun + "> --dry-run`, then turn it on with `" + vocabulary.ClockNouns + " trust <" + vocabulary.ClockNoun + "> --resume`. How to write one: `" +
			product.Command + " guide " + vocabulary.ClockNouns + "`.",
		Example: "  " + product.Command + " " + vocabulary.ClockNouns + " create standup --from ./standup.prompt",
		Args:    cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			if ext := strings.ToLower(filepath.Ext(src.from)); ext == ".yaml" || ext == ".yml" {
				r, warning, err := a.AddIn(cmd.Context(), g.store, args[0], src.from, false)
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
			r, warning, err := a.CreatePrompt(cmd.Context(), g.store, args[0], src.file(), source, false)
			warn(cmd, warning)
			if err != nil {
				return err
			}
			return added(cmd, a, g, r.Name, r.Path)
		}),
	})
	src.add(cmd)
	jsonFlag(cmd.Flags(), Change{})
	if g.hook() {
		return notATool(cmd, "adding a "+vocabulary.EventNoun+" is mine: it acts on outside event data")
	}
	return cmd
}

func newClockAddCmd(g group) *cobra.Command {
	var from string
	cmd := g.adapt(&cobra.Command{
		Use:   "add <" + vocabulary.ClockNoun + ">",
		Short: "Add a " + vocabulary.ClockNoun + " from its file: a prompt, or a program's " + vocabulary.ClockNoun + ".yaml beside its executable; it starts paused and untrusted",
		Long: "--from is the " + vocabulary.ClockNoun + "'s file: a Dotprompt file (a prompt), or a " + vocabulary.ClockNoun + ".yaml naming the executable beside it " +
			"(a program), which is copied with it into the " + vocabulary.ClockNoun + "'s folder; that copy is what runs, only once trusted, dry " +
			"runs included. Its file says what sets it off: a schedule, nothing (by hand), or a stream's events (on). It's " +
			"added paused and untrusted: review and turn it on with `" + product.Command + " " + vocabulary.ClockNouns + " trust <" + vocabulary.ClockNoun + "> " +
			"--resume` (which trusts what it depends on too). Only you add one this way, from a terminal. How to write one: `" +
			product.Command + " guide " + vocabulary.ClockNouns + "`.",
		Example: "  " + product.Command + " " + vocabulary.ClockNouns + " add open-meet --from ./open-meet/" + vocabulary.ClockNoun + ".yaml\n" +
			"  " + product.Command + " " + vocabulary.ClockNouns + " add triage --from ./triage.prompt",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			if from == "" || from == "-" {
				return errors.New("a " + vocabulary.ClockNoun + " is added from its file's path (--from <path>), in a terminal")
			}
			r, warning, err := a.AddIn(cmd.Context(), g.store, args[0], from, false)
			warn(cmd, warning)
			if err != nil {
				return err
			}
			return added(cmd, a, g, r.Name, r.Path)
		}),
	})
	cmd.Flags().StringVar(&from, "from", "", "the "+vocabulary.ClockNoun+"'s file: a .prompt file, or a "+vocabulary.ClockNoun+".yaml with its executable beside it")
	hideFromMCP(cmd, "from")
	jsonFlag(cmd.Flags(), Change{})
	return notATool(cmd, "adding a "+vocabulary.ClockNoun+" from its file is mine, in a terminal: a program or a "+vocabulary.ClockNoun+" on events runs code or acts on outside data")
}

func added(cmd *cobra.Command, a *engine.App, g group, name, path string) error {
	off := false
	text := fmt.Sprintf("Added %s (%s), paused and not trusted.", name, path)
	x, err := g.find(a, name)
	switch {
	case err != nil:
	case x.On() != nil:
		text = fmt.Sprintf("Added the "+vocabulary.EventNoun+" %s (%s), off and not trusted. It runs when %s.\nTurn it on (trust it, and listen): %s "+vocabulary.EventNouns+" trust %s --resume",
			name, path, a.LabeledOn(*x.On()).String(), product.Command, name)
	case x.Program() != nil:
		text = fmt.Sprintf("Added the program %s (%s), paused and not trusted: it runs only once you trust it, dry runs too.\n"+
			"Turn it on (trust it and run it on its schedule): %s "+vocabulary.ClockNouns+" trust %s --resume", name, x.Program().Executable, product.Command, name)
	default:
		text += "\n" + x.Try(a) + "\nTurn it on (trust it, and what it depends on): " + product.Command + " " + g.name() + " trust " + name + " --resume"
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
	cmd := g.adapt(&cobra.Command{
		Use:   "update <" + vocabulary.ClockNoun + ">",
		Short: "Replace a " + vocabulary.ClockNoun + "'s file, validated first (its settings are kept)",
		Long: "Replaces the " + vocabulary.ClockNoun + "'s file after validating it like any " + vocabulary.ClockNoun + ". Its settings are kept; changing what it " +
			"can reach, its program or what sets it off takes its trust away. A prompt on a schedule (or by hand) takes " +
			"its new text as --source or on stdin; anything else comes from its file's path (--from), in a terminal, as " +
			"`" + vocabulary.ClockNouns + " add` takes it: a program's executable is copied again. How to write one: `" + product.Command +
			" guide " + vocabulary.ClockNouns + "`.",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			var err error
			var warning, path string
			if src.from != "" && src.from != "-" {
				var r hooks.Hook
				r, warning, err = a.AddIn(cmd.Context(), g.store, name, src.from, true)
				path = r.Path
			} else {
				var source string
				if source, err = src.read(cmd.InOrStdin()); err != nil {
					return err
				}
				var r hooks.Hook
				r, warning, err = a.CreatePrompt(cmd.Context(), g.store, name, src.file(), source, true)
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
	})
	src.add(cmd)
	jsonFlag(cmd.Flags(), Change{})
	if g.hook() {
		return notATool(cmd, "changing a "+vocabulary.EventNoun+" is mine: it acts on outside event data")
	}
	return cmd
}

func newClockDeleteCmd(g group) *cobra.Command {
	cmd := g.adapt(&cobra.Command{
		Use:   "delete <" + vocabulary.ClockNoun + ">",
		Short: "Delete a " + vocabulary.ClockNoun + ": its folder, settings, trust, secrets and memories (its run history and data folder are kept)",
		Args:  cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			d, err := a.Delete(g.store, args[0])
			if err != nil {
				return err
			}
			return emit(cmd, Change{Name: args[0], Path: d.Path}, d.Text)
		}),
	})
	jsonFlag(cmd.Flags(), Change{})
	return cmd
}

func newClockCheckCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check [<" + vocabulary.ClockNoun + ">]",
		Short: "Check " + vocabulary.ClockNouns + " would run: file, settings, servers connect, allowlisted tools exist",
		Long: "Without calling the model or any tool: parses each " + vocabulary.ClockNoun + " file, resolves its settings (required " +
			"parameters set, folder exists), checks every server it uses is provided, connects to its servers and " +
			"confirms each allowlisted tool is offered by exactly one of them, as a run would, checks the servers " +
			"its plugins reach are signed in, and checks its model's provider is set up (a model on an OpenAI-compatible API: the server is asked for " +
			"its models). A program: its description file and settings, and its secrets stored. Without a " + vocabulary.ClockNoun + ", " +
			"it checks every " + vocabulary.ClockNoun + ". Fails if any " + vocabulary.ClockNoun + " has a problem.",
		Annotations: readOnly(),
		Args:        cobra.MaximumNArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			var rows []engine.HookView
			broken := func(name, why string) {
				rows = append(rows, engine.HookView{Entry: runstatus.Entry{Name: name, Problems: []runstatus.Problem{{Text: why}}}})
			}
			status, _ := a.RunStatus()
			if len(args) == 1 {
				x, err := clockGroup.find(a, args[0])
				if err != nil {
					broken(args[0], err.Error())
				} else {
					rows = append(rows, x.CheckedView(cmd.Context(), a, status, time.Now()))
				}
			} else {
				all, bad, err := clockGroup.all(a)
				if err != nil {
					return err
				}
				for _, b := range bad {
					broken(b.Path, b.Err.Error())
				}
				for _, x := range all {
					rows = append(rows, x.CheckedView(cmd.Context(), a, status, time.Now()))
				}
			}
			return reportChecks(cmd, rows, vocabulary.ClockNouns, func(r engine.HookView) (bool, string) {
				var warn string
				for _, w := range r.Warnings {
					warn += "\n      warning: " + w
				}
				i := slices.IndexFunc(r.Problems, func(p runstatus.Problem) bool { return !p.Untrusted })
				if i < 0 {
					return true, fmt.Sprintf("ok    %s (%d tools)%s", r.Name, len(r.CheckedTools), warn)
				}
				return false, fmt.Sprintf("FAIL  %s: %s%s", r.Name, r.Problems[i].Text, warn)
			})
		}),
	}
	jsonFlag(cmd.Flags(), []engine.HookView{})
	return cmd
}
