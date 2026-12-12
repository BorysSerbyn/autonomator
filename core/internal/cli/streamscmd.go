package cli

import (
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/BorysSerbyn/autonomator/core/internal/trust"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func newStreamsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "streams",
		Short: "Streams: programs the daemon runs to hear about events, for hooks to act on",
		Long: "A stream is a program that prints events as JSON lines, for hooks' triggers to pick from. It's polled " +
			"(mode poll: run every interval, printing what's new since its cursor) or live (one long-lived process " +
			"printing events as they happen). It runs while a hook that's on listens to it. How to write one: `" +
			product.Command + " guide hooks`.",
	}
	cmd.AddCommand(newStreamsListCmd(), newStreamsShowCmd(), newStreamsAddCmd(false), newStreamsAddCmd(true),
		newStreamsDeleteCmd(), newStreamsTrustCmd(), newStreamsPauseCmd(false), newStreamsPauseCmd(true))
	return cmd
}

func streamViews(a *engine.App, names ...string) ([]engine.StreamView, error) {
	vs, err := a.StreamViews(names)
	for i := range vs {
		vs[i].Actions = origin{}.actions(streamRowState(vs[i]))
	}
	return vs, err
}

func newStreamsListCmd() *cobra.Command {
	var scope listScope
	cmd := &cobra.Command{
		Use:         "list",
		Short:       "List streams: their mode, trust, the hooks listening and how they last went",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			rows, err := scoped(cmd, a, scope, "streams", func() ([]engine.StreamView, error) {
				ws, broken, err := a.Streams()
				if err != nil {
					return nil, err
				}
				warnBroken(cmd, broken)
				names := make([]string, len(ws))
				for i, w := range ws {
					names[i] = w.Name
				}
				return streamViews(a, names...)
			})
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			out := cmd.OutOrStdout()
			if len(rows) == 0 {
				fmt.Fprintf(out, "No streams. Add one with `%s streams add <name> --from <folder>/%s` (`%s guide hooks`).\n",
					product.Command, streams.DescriptionFile, product.Command)
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tMODE\tENABLED\tTRUSTED\tHOOKS\tSTATE")
			for _, w := range rows {
				hooksText := strings.Join(w.Hooks, ", ")
				if hooksText == "" {
					hooksText = "-"
				}
				fmt.Fprintf(tw, "%s\t%s\t%v\t%v\t%s\t%s\n", rowName(w.Name, w.RemoteState), w.Mode, w.Enabled, w.Trusted, hooksText, oneLine(streamState(w), 50))
			}
			return tw.Flush()
		}),
	}
	jsonFlag(cmd.Flags(), []engine.StreamView{})
	scope.flags(cmd)
	return cmd
}

func newStreamsShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "show <stream>",
		Short:       "Show a stream: its description file, trust, the hooks listening and how it last went",
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			d, err := remoteOr(cmd, a, args, func() (engine.StreamView, error) {
				w, err := a.FindStream(args[0])
				if err != nil {
					return engine.StreamView{}, err
				}
				vs, err := streamViews(a, w.Name)
				if err != nil {
					return engine.StreamView{}, err
				}
				vs[0].Source = w.Source
				return vs[0], nil
			})
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), d)
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "%s (%s)\n  mode      %s\n  enabled   %v\n  trusted   %v\n  hooks     %s\n", d.Name, d.Path, d.Mode,
				d.Enabled, d.Trusted, strings.Join(d.Hooks, ", "))
			for i, e := range d.Events {
				label := "  events    "
				if i > 0 {
					label = "            "
				}
				heard := "no hook"
				if len(e.Hooks) > 0 {
					heard = strings.Join(e.Hooks, ", ")
				}
				fmt.Fprintf(out, "%s%s: %s (%s)\n", label, e.Type, e.Label, heard)
			}
			if d.Held != "" {
				fmt.Fprintf(out, "  held      %s\n", d.Held)
			}
			if d.Error != "" {
				fmt.Fprintf(out, "  error     %s\n", d.Error)
			}
			if d.Hint != "" {
				fmt.Fprintf(out, "  hint      %s\n", d.Hint)
			}
			fmt.Fprintf(out, "\n%s", d.Source)
			return nil
		}),
	}
	jsonFlag(cmd.Flags(), engine.StreamView{})
	return forwarded(cmd)
}

func newStreamsAddCmd(update bool) *cobra.Command {
	var from string
	use, short := "add <stream>", "Add a stream from its stream.yaml (its executable beside it); it runs once trusted"
	if update {
		use, short = "update <stream>", "Replace a stream's copy from its stream.yaml; a changed one needs trusting again"
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Long: "--from is the stream's description file, stream.yaml: it and the executable it names are copied into the " +
			"app's streams folder, and that copy is what runs. It runs only once trusted (`" + product.Command +
			" streams trust <stream>`), and only while a hook that's on listens to it. Only you add a stream, from a terminal.",
		Example: "  " + product.Command + " streams add calendar --from ./calendar/stream.yaml",
		Args:    cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			if from == "" || from == "-" {
				return errors.New("a stream is added from its description file's path (--from <path>/" + streams.DescriptionFile + "), in a terminal")
			}
			w, err := a.AddStream(name, from, update)
			if err != nil {
				return err
			}
			enabled, _ := a.Enabled(engine.StreamInstallation(w))
			out := StreamChange{Stream: name, Path: w.Path, Enabled: &enabled}
			hint := ""
			if h := engine.StreamHint(w); h != "" {
				hint = "\nHint: " + h + "."
			}
			if !update {
				return emit(cmd, out, fmt.Sprintf("Added the stream %s (%s), not trusted: it runs only once you trust it.\n"+
					"Trusting a hook that listens to it trusts it too (%s hooks trust <hook> --resume), or: %s streams trust %s%s",
					name, w.Path, product.Command, product.Command, name, hint))
			}
			text := fmt.Sprintf("Updated the stream %s (%s).", name, w.Path)
			if why, err := a.StreamUntrusted(w); err == nil && why != "" {
				text += " It isn't trusted: " + why
			}
			for _, h := range a.StreamView(name).Hooks {
				if x, err := a.FindHook(h); err == nil {
					if err := a.CheckOn(*x.On()); err != nil {
						text += fmt.Sprintf("\nThe hook %s hears nothing: %v.", h, err)
					}
				}
			}
			return emit(cmd, out, text+hint)
		}),
	}
	cmd.Flags().StringVar(&from, "from", "", "the stream's description file, with its executable beside it")
	hideFromMCP(cmd, "from")
	jsonFlag(cmd.Flags(), StreamChange{})
	return cmd
}

func newStreamsDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <stream>",
		Short: "Delete a stream: its copy, settings, trust, secrets and state (the hooks listening to it stay)",
		Args:  cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			d, err := a.Delete(engine.GroupStreams, name)
			if err != nil {
				return err
			}
			return emit(cmd, StreamChange{Stream: name, Path: d.Path}, d.Text)
		}),
	}
	jsonFlag(cmd.Flags(), StreamChange{})
	return cmd
}

func newStreamsTrustCmd() *cobra.Command {
	var yes, check bool
	cmd := &cobra.Command{
		Use:   "trust <stream>",
		Short: "Review a stream's executable and secrets, and trust it to run",
		Long: "Shows the executable that runs (its checksum), its arguments and secrets, and what changed since you last " +
			"trusted it, then asks. Another executable or a changed description file takes the trust away. The hooks that " +
			"listen to it need trusting of their own.",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			w, err := a.FindStream(args[0])
			if err != nil {
				return err
			}
			review, err := a.Review(engine.StreamInstallation(w))
			if err != nil {
				return err
			}
			out := a.StreamView(w.Name)
			if out.Trusted && !check {
				return emit(cmd, out, w.Name+" is already trusted as it is now.")
			}
			if !wantsJSON(cmd) {
				describeStream(cmd, out)
				describePermissions(cmd.OutOrStdout(), out.Permissions)
			}
			if check {
				return emit(cmd, out, "\nNothing trusted (--check only reviews).")
			}
			if err := confirmTrust(cmd, yes, "\nTrust "+w.Name+" to run?"); err != nil {
				return err
			}
			if err := a.TrustWith(map[string]trust.Approval{w.Name: review.Approval}); err != nil {
				return err
			}
			return emit(cmd, a.StreamView(w.Name), "Trusted "+w.Name+".")
		}),
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask (after reviewing it)")
	cmd.Flags().BoolVar(&check, "check", false, "only show what it runs and what changed; trust nothing")
	cmd.MarkFlagsMutuallyExclusive("check", "yes")
	cmd.Annotations = map[string]string{annReadOnlyWith: "check"}
	jsonFlag(cmd.Flags(), engine.StreamView{})
	return cmd
}

func describeStream(cmd *cobra.Command, out engine.StreamView) {
	w := cmd.OutOrStdout()
	p := out.Program
	fmt.Fprintf(w, "%s is a %s stream; trusting it lets it run:\n", out.Name, out.Mode)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "  executable\t%s\n", p.Executable)
	fmt.Fprintf(tw, "  sha-256\t%s\n", p.Checksum)
	if len(p.Args) > 0 {
		fmt.Fprintf(tw, "  arguments\t%s\n", strings.Join(p.Args, " "))
	}
	for _, s := range p.Secrets {
		fmt.Fprintf(tw, "  secret\t%s (as $%s)\n", s.Name, s.Env)
	}
	for _, e := range out.Events {
		fmt.Fprintf(tw, "  event\t%s: %s\n", e.Type, e.Label)
	}
	_ = tw.Flush()
	if len(out.Changes) > 0 {
		fmt.Fprintf(w, "\nSince you last trusted it, it %s.\n", strings.Join(out.Changes, "; "))
	}
}

func newStreamsPauseCmd(resume bool) *cobra.Command {
	use, short, verb := "pause <stream>", "Stop a stream: its process ends, and it isn't run until resumed", "Paused"
	if resume {
		use, short, verb = "resume <stream>", "Let a paused stream run again", "Resumed"
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Long: "Pausing a stream stops it (the daemon ends its process within about a second) and keeps it " +
			"stopped: the hooks listening to it hear nothing until it's resumed. Its cursor and the events it has seen are kept.",
		Args: cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			w, err := a.FindStream(args[0])
			if err != nil {
				return err
			}
			if err := a.SetEnabled(engine.StreamInstallation(w), resume); err != nil {
				return err
			}
			return emit(cmd, StreamChange{Stream: w.Name, Path: w.Path, Enabled: &resume}, fmt.Sprintf("%s %s.", verb, w.Name))
		}),
	}
	jsonFlag(cmd.Flags(), StreamChange{})
	return cmd
}

func streamState(w engine.StreamView) string {
	switch {
	case w.Held != "":
		return "stopped: " + w.Held
	case w.Error != "":
		return "error: " + w.Error
	}
	return "-"
}
