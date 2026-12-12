package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func newRoutinesTrustCmd() *cobra.Command {
	var yes, check, resume bool
	cmd := &cobra.Command{
		Use:   "trust <routine>",
		Short: "Review what a routine can reach, and trust it to run for real (--resume: and turn it on)",
		Long: "Shows the routine's servers, its tools (which ones write), built-in tools, plugin settings and folder, " +
			"and what changed since you last trusted it, then asks. A routine runs for real only while what it can " +
			"reach is what you trusted; a change to it (a new server or tool, another folder, ...) takes the trust " +
			"away until you trust it again. Its prompt, schedule and other settings don't. Dry runs never need it. " +
			"A program shows the executable that runs (its checksum), whether it writes, its arguments and secrets; " +
			"another executable or a changed description file takes the trust away, and it runs only while trusted, " +
			"dry runs included. " +
			"With --resume it also lets the routine run on its schedule (as `routines resume` does), in the same " +
			"yes: turning a routine on is one step.",
		Example: "  " + product.Command + " routines trust digest --check --json   # review only\n" +
			"  " + product.Command + " routines trust digest --yes --resume    # trust it and run it on its schedule",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			x, err := a.FindAny(args[0])
			if err != nil {
				return err
			}
			return trustRunnable(cmd, a, x, yes, check, resume)
		}),
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask (after reviewing what it can reach)")
	cmd.Flags().BoolVar(&check, "check", false, "only show what it can reach and what changed; trust nothing (frontends review with it, then trust with --yes)")
	cmd.Flags().BoolVar(&resume, "resume", false, "also let it run on its schedule, if it's paused (turns it on in one step)")
	cmd.MarkFlagsMutuallyExclusive("check", "yes")
	cmd.MarkFlagsMutuallyExclusive("check", "resume")
	cmd.Annotations = map[string]string{annReadOnlyWith: "check"}
	jsonFlag(cmd.Flags(), engine.TrustOutput{})
	return cmd
}

func trustRunnable(cmd *cobra.Command, a *engine.App, x *engine.Hook, yes, check, resume bool) error {
	r, err := a.ReviewTrust(x)
	if err != nil {
		return err
	}
	name, out := x.Name(), &r.Out
	resuming := resume && r.CanResume
	also := len(out.Also) > 0
	question := "Trust " + name + " to run for real with this"
	if also {
		question = "Trust " + name + " and its " + strings.Join(out.Also, " and its ") + " to run for real with this"
	}
	if resuming {
		question += ", and " + r.TurnOn
	}
	switch {
	case out.Trusted && !check && !resuming && !also:
		return emit(cmd, *out, name+" is already trusted with what it can reach now.")
	case out.Trusted && !check && !also:
		if !wantsJSON(cmd) {
			fmt.Fprintln(cmd.OutOrStdout(), name+" is already trusted with what it can reach now.")
		}
		question = strings.Replace(capitalize(r.TurnOn), " it ", " "+name+" ", 1)
	default:
		showTrust(cmd, a, x, r)
		if check {
			note := "\nNothing trusted (--check only reviews)."
			if out.Trusted {
				note = "\nIt's trusted with what it can reach now."
			}
			return emit(cmd, *out, note)
		}
		question = "\n" + question
	}
	if err := confirmTrust(cmd, yes, question+"?"); err != nil {
		return err
	}
	done, err := a.ApplyTrust(x, r, resuming)
	if err != nil {
		return err
	}
	return emit(cmd, *out, done)
}

func confirmTrust(cmd *cobra.Command, yes bool, question string) error {
	switch {
	case yes:
		return nil
	case !isTerminal(os.Stdin):
		return errors.New("trusting is your decision: run it in a terminal, or add --yes after reviewing the above")
	case !newPrompt(cmd).Confirm(question, false):
		return errors.New("nothing changed")
	}
	return nil
}

func showTrust(cmd *cobra.Command, a *engine.App, x *engine.Hook, r *engine.TrustReview) {
	a.InspectTrust(cmd.Context(), x, r)
	out := r.Out
	if wantsJSON(cmd) {
		return
	}
	describeSurface(cmd, out)
	for _, also := range out.Also {
		if app, ok := strings.CutPrefix(also, "app "); ok {
			if t, _, err := appTrust(a, app); err == nil {
				describeExternalApp(cmd, t)
			}
		}
	}
	if len(out.SignIns) > 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "It needs signing in before it works: %s.\n", a.SignInCommands(out.SignIns))
	}
	describeHolds(cmd.OutOrStdout(), out.Holds)
	describePermissions(cmd.OutOrStdout(), out.Permissions)
}

func describeHolds(w io.Writer, held []engine.AppDependencyView) {
	if len(held) == 0 {
		return
	}
	fmt.Fprintln(w, "It holds these apps closed while it runs (quitting them first, and opening them again after if they were running):")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, d := range held {
		state := "not running"
		switch {
		case d.Fix != "":
			state = d.Problem + "; fix: " + d.Fix
		case d.Problem != "":
			state = d.Problem
		case d.Running:
			state = "running now: it's quit when this runs"
		}
		fmt.Fprintf(tw, "  %s\t%s\n", d.Name, state)
	}
	_ = tw.Flush()
}

func describePermissions(w io.Writer, needs []engine.PermissionNeed) {
	if len(needs) == 0 {
		return
	}
	fmt.Fprintln(w, "It needs these permissions from the OS (trusting it covers them; it doesn't run while one isn't granted):")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, n := range needs {
		var by []string
		for _, s := range n.By {
			by = append(by, s.Kind+" "+s.Name)
		}
		line := fmt.Sprintf("  %s\t%s\t(%s)", n.Label, permissionStateText(n.State), strings.Join(by, ", "))
		if n.Blocks() {
			line += "\tfix: " + engine.PermissionFix(n)
		}
		fmt.Fprintln(tw, line)
	}
	_ = tw.Flush()
}

func describeSurface(cmd *cobra.Command, out engine.TrustOutput) {
	w := cmd.OutOrStdout()
	if out.Hook {
		describeHook(w, out)
	}
	if out.Program != nil {
		describeProgram(w, out)
		return
	}
	fmt.Fprintf(w, "%s can reach:\n", out.Routine)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	none := func(l []string) string {
		if len(l) == 0 {
			return "(none)"
		}
		return strings.Join(l, ", ")
	}
	fmt.Fprintf(tw, "  servers\t%s\n", none(out.Surface.Servers))
	if out.ToolsError != "" {
		fmt.Fprintf(tw, "  tools\t%s\t(couldn't check which write: %s)\n", none(out.Surface.Tools), out.ToolsError)
	} else {
		var writes, reads []string
		for _, t := range out.Tools {
			if t.ReadOnly {
				reads = append(reads, t.Name)
			} else {
				writes = append(writes, t.Name+" ("+t.Server+")")
			}
		}
		fmt.Fprintf(tw, "  writes\t%s\n", none(writes))
		fmt.Fprintf(tw, "  reads\t%s\n", none(reads))
	}
	if len(out.Surface.BuiltinTools) > 0 {
		fmt.Fprintf(tw, "  built-in tools\t%s\n", none(out.Surface.BuiltinTools))
	}
	folder := out.Surface.Folder
	if folder == "" {
		folder = "(an empty temporary folder)"
	}
	fmt.Fprintf(tw, "  folder\t%s\n", folder)
	for name, section := range out.Surface.Plugins {
		fmt.Fprintf(tw, "  %s plugin\t%v\n", name, section)
	}
	_ = tw.Flush()
	if len(out.Changes) > 0 {
		fmt.Fprintf(w, "\nSince you last trusted it, it %s.\n", strings.Join(out.Changes, "; "))
	}
}

func describeProgram(w io.Writer, out engine.TrustOutput) {
	p := out.Program
	if out.Hook {
		fmt.Fprintln(w, "Trusting it lets it run:")
	} else {
		fmt.Fprintf(w, "%s is a program; trusting it lets it run:\n", out.Routine)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "  executable\t%s\n", p.Executable)
	fmt.Fprintf(tw, "  sha-256\t%s\n", p.Checksum)
	fmt.Fprintf(tw, "  writes\t%v\n", p.Writes)
	if len(p.Args) > 0 {
		fmt.Fprintf(tw, "  arguments\t%s\n", strings.Join(p.Args, " "))
	}
	for _, s := range p.Secrets {
		fmt.Fprintf(tw, "  secret\t%s (as $%s)\n", s.Name, s.Env)
	}
	_ = tw.Flush()
	if len(out.Changes) > 0 {
		fmt.Fprintf(w, "\nSince you last trusted it, it %s.\n", strings.Join(out.Changes, "; "))
	}
}

func describeHook(w io.Writer, out engine.TrustOutput) {
	t := out.Trigger
	on := hooks.On{Stream: t.Stream, Type: t.Type}
	if out.On != nil {
		on = *out.On
	}
	fmt.Fprintf(w, "%s is a hook; it runs when %s", out.Routine, on.String())
	if t.Batch {
		fmt.Fprint(w, ", in batches")
	}
	fmt.Fprintln(w, ".")
	if wt := out.Stream; wt != nil {
		switch {
		case wt.Trusted:
			fmt.Fprintf(w, "Its stream %s is trusted.\n", wt.Name)
		case !slices.Contains(out.Also, "stream "+wt.Name):
			fmt.Fprintf(w, "Its stream %s can't be trusted: %s.\n", wt.Name, wt.Untrusted)
		default:
			fmt.Fprintf(w, "Its stream %s isn't trusted (%s); trusting the hook trusts it too. It runs:\n", wt.Name, wt.Untrusted)
			tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
			fmt.Fprintf(tw, "  executable\t%s\n", wt.Program.Executable)
			fmt.Fprintf(tw, "  sha-256\t%s\n", wt.Program.Checksum)
			if len(wt.Program.Args) > 0 {
				fmt.Fprintf(tw, "  arguments\t%s\n", strings.Join(wt.Program.Args, " "))
			}
			for _, s := range wt.Program.Secrets {
				fmt.Fprintf(tw, "  secret\t%s (as $%s)\n", s.Name, s.Env)
			}
			for _, e := range wt.Events {
				fmt.Fprintf(tw, "  event\t%s: %s\n", e.Type, e.Label)
			}
			_ = tw.Flush()
			if len(wt.Changes) > 0 {
				fmt.Fprintf(w, "Since you last trusted it, it %s.\n", strings.Join(wt.Changes, "; "))
			}
		}
	}

	for _, warn := range out.Warnings {
		fmt.Fprintf(w, "Warning: %s.\n", warn)
	}
	fmt.Fprintln(w)
}
