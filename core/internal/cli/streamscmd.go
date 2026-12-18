package cli

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func newStreamsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "streams",
		Aliases: []string{formerStreams},
		Short:   "Streams: programs the daemon runs to hear about events, for " + edge.EventNouns + " to act on",
		Long: "A stream is a program that prints events as JSON lines, for " + edge.EventNouns + "' triggers to pick from. It's polled " +
			"(mode poll: run every interval, printing what's new since its cursor) or live (one long-lived process " +
			"printing events as they happen). It runs while a " + edge.EventNoun + " that's on listens to it. How to write one: `" +
			product.Command + " guide " + edge.EventNouns + "`.",
	}
	cmd.AddCommand(newStreamsListCmd(), newStreamsShowCmd(), newStreamsAddCmd(false), newStreamsAddCmd(true),
		newStreamsDeleteCmd(), newStreamsTrustCmd(), newStreamsPauseCmd(false), newStreamsPauseCmd(true), newStreamsDismissCmd())
	return cmd
}

func newStreamsListCmd() *cobra.Command {
	var scope listScope
	cmd := &cobra.Command{
		Use:         "list",
		Short:       "List streams: their mode, trust, the " + edge.EventNouns + " listening and how they last went",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			rows, err := scoped(cmd, a, scope, "streams", func() ([]views.StreamView, error) {
				ws, broken, err := a.Streams()
				if err != nil {
					return nil, err
				}
				warnBroken(cmd, broken)
				names := make([]string, len(ws))
				for i, w := range ws {
					names[i] = w.Name
				}
				vs, err := a.StreamViews(names)
				return views.Streams(vs), err
			})
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			out := cmd.OutOrStdout()
			if len(rows) == 0 {
				fmt.Fprintf(out, "No streams. Add one with `%s streams add <name> --from <folder>/%s` (`%s guide "+edge.EventNouns+"`).\n",
					product.Command, store.StreamFile, product.Command)
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tMODE\tENABLED\tTRUSTED\t"+strings.ToUpper(edge.EventNouns)+"\tSTATE")
			for _, w := range rows {
				listening := cmp.Or(dependentsText(w.Dependents), "-")
				fmt.Fprintf(tw, "%s\t%s\t%v\t%v\t%s\t%s\n", rowName(w.Name, w.RemoteState), w.Mode, w.Enabled, w.Trusted, listening, oneLine(w.Summary, 50))
			}
			return tw.Flush()
		}),
	}
	jsonFlag(cmd.Flags(), []views.StreamView{})
	scope.flags(cmd)
	return cmd
}

func newStreamsShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "show <stream>",
		Short:       "Show a stream: its description file, trust, the " + edge.EventNouns + " listening and how it last went",
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			d, err := remoteOr(cmd, a, args, func() (views.StreamView, error) {
				w, err := a.FindStream(args[0])
				if err != nil {
					return views.StreamView{}, err
				}
				vs, err := a.StreamViews([]string{w.Name})
				if err != nil {
					return views.StreamView{}, err
				}
				vs[0].Source = w.Source
				return views.Stream(vs[0]), nil
			})
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), d)
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "%s (%s)\n  mode      %s\n  enabled   %v\n  trusted   %v\n  "+edge.EventNouns+"  %s\n", d.Name, d.Path, d.Mode,
				d.Enabled, d.Trusted, dependentsText(d.Dependents))
			for i, e := range d.Events {
				label := "  events    "
				if i > 0 {
					label = "            "
				}
				heard := "no " + edge.EventNoun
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
	jsonFlag(cmd.Flags(), views.StreamView{})
	return served(forwarded(cmd), true)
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
			" streams trust <stream>`), and only while a " + edge.EventNoun + " that's on listens to it. Only you add a stream, from a terminal.",
		Example: "  " + product.Command + " streams add calendar --from ./calendar/stream.yaml",
		Args:    cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			if from == "" || from == "-" {
				return errors.New("a stream is added from its description file's path (--from <path>/" + store.StreamFile + "), in a terminal")
			}
			w, err := a.AddStream(store.Writers(), name, from, update)
			if err != nil {
				return err
			}
			enabled, _ := a.Enabled(engine.StreamInstallation(w))
			out := Change{Name: name, Path: w.Path, Enabled: &enabled}
			hint := ""
			if engine.StreamUndeclared(w) {
				hint = "\nHint: " + views.StreamHint() + "."
			}
			if !update {
				return emit(cmd, out, fmt.Sprintf("Added the stream %s (%s), not trusted: it runs only once you trust it.\n"+
					"Trusting a "+edge.EventNoun+" that listens to it trusts it too (%s "+edge.Tree+" trust <"+edge.EventNoun+"> --resume), or: %s streams trust %s%s",
					name, w.Path, product.Command, product.Command, name, hint))
			}
			text := fmt.Sprintf("Updated the stream %s (%s).", name, w.Path)
			if why, err := untrustedNow(a, engine.StreamInstallation(w)); err == nil && !why.IsZero() {
				text += " It isn't trusted: " + views.Say(why)
			}
			v, err := a.StreamView(name)
			if err != nil {
				return err
			}
			for _, h := range v.Dependents {
				if x, err := a.Runnable(h.Name); err == nil && x.On() != nil {
					if err := a.CheckOn(*x.On()); err != nil {
						text += fmt.Sprintf("\nThe "+edge.EventNoun+" %s hears nothing: %v.", h.Name, err)
					}
				}
			}
			return emit(cmd, out, text+hint)
		}),
	}
	cmd.Flags().StringVar(&from, "from", "", "the stream's description file, with its executable beside it")
	hideFromMCP(cmd, "from")
	jsonFlag(cmd.Flags(), Change{})
	return notATool(cmd, "adding or changing a stream is mine: it runs code, added from its file's path in a terminal")
}

func newStreamsDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <stream>",
		Short: "Delete a stream: its copy, settings, trust, secrets and state (the " + edge.EventNouns + " listening to it stay)",
		Args:  cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			d, err := a.Delete(store.Writers(), engine.Streams, name)
			if err != nil {
				return err
			}
			return emit(cmd, Change{Name: name, Path: d.Path}, views.Say(d.Text))
		}),
	}
	jsonFlag(cmd.Flags(), Change{})
	return cmd
}

func newStreamsDismissCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dismiss <stream>",
		Short: "Forget a stream's last error: it shows again only if the stream fails again",
		Long: "A stream's last error stays until it prints an event, which a quiet stream may never do once it's working " +
			"again. Dismissing it forgets the error, and the " + edge.EventNouns + " listening to it stop being held up by it.",
		Args: cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			if err := a.DismissStreamError(name); err != nil {
				return err
			}
			return emit(cmd, Change{Name: name}, "Dismissed the stream "+name+"'s last error.")
		}),
	}
	jsonFlag(cmd.Flags(), Change{})
	return cmd
}

func newStreamsTrustCmd() *cobra.Command {
	var yes, check bool
	cmd := &cobra.Command{
		Use:   "trust <stream>",
		Short: "Review a stream's executable and secrets, and trust it to run",
		Long: "Shows the executable that runs (its checksum), its arguments and secrets, and what changed since you last " +
			"trusted it, then asks. Another executable or a changed description file takes the trust away. The " + edge.EventNouns + " that " +
			"listen to it need trusting of their own.",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			x, err := a.Installation(engine.Streams, args[0])
			if err != nil {
				return err
			}
			r, err := a.ReviewTrust(x)
			if err != nil {
				return err
			}
			view := func() (any, error) {
				v, err := a.StreamView(x.Name())
				return views.Stream(v), err
			}
			return trustFlow(cmd, a, x, r, trusting{yes: yes, check: check, what: " to run", view: view, describe: func() error {
				v, err := a.StreamView(x.Name())
				if err != nil || wantsJSON(cmd) {
					return err
				}
				out := views.Stream(v)
				describeStream(cmd, out)
				for _, row := range out.Dependencies {
					if row.App != nil && row.TrustedToo {
						describeExternalApp(cmd, *row.App)
					}
				}
				describePermissions(cmd.OutOrStdout(), out.Dependencies)
				return nil
			}})
		}),
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask (after reviewing it)")
	cmd.Flags().BoolVar(&check, "check", false, "only show what it runs and what changed; trust nothing")
	cmd.MarkFlagsMutuallyExclusive("check", "yes")
	cmd.Annotations = map[string]string{annReadOnlyWith: "check"}
	jsonFlag(cmd.Flags(), views.StreamView{})
	return notATool(cmd, "trusting a stream is my decision, after reviewing what it runs")
}

func describeStream(cmd *cobra.Command, out views.StreamView) {
	w := cmd.OutOrStdout()
	fmt.Fprintf(w, "%s is a %s stream; trusting it lets it run:\n", out.Name, out.Mode)
	describeRuns(w, out.Program, false, out.Events, out.Changes)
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
			"stopped: the " + edge.EventNouns + " listening to it hear nothing until it's resumed. Its cursor and the events it has seen are kept.",
		Args: cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			w, err := a.FindStream(args[0])
			if err != nil {
				return err
			}
			if err := a.SetEnabled(engine.StreamInstallation(w), resume); err != nil {
				return err
			}
			return emit(cmd, Change{Name: w.Name, Path: w.Path, Enabled: &resume}, fmt.Sprintf("%s %s.", verb, w.Name))
		}),
	}
	jsonFlag(cmd.Flags(), Change{})
	return cmd
}
