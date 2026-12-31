package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func newTrustCmd(g group) *cobra.Command {
	var yes, check, resume, all bool
	cmd := (&cobra.Command{
		Use:   "trust <" + edge.Noun + ">",
		Short: "Review what an " + edge.Noun + " can reach, and trust it to run for real (--resume: and turn it on)",
		Long: "Shows the " + edge.Noun + "'s servers, its tools (which ones write), built-in tools, plugin settings and folder, " +
			"and what changed since you last trusted it, then asks. A " + edge.Noun + " runs for real only while what it can " +
			"reach is what you trusted; a change to it (a new server or tool, another folder, ...) takes the trust " +
			"away until you trust it again. Its prompt, schedule and other settings don't. Dry runs never need it. " +
			"A program shows the executable that runs (its checksum), whether it writes, its arguments and secrets; " +
			"another executable or a changed description file takes the trust away, and it runs only while trusted, " +
			"dry runs included. " +
			"One on events shows what it acts on too (its stream and event type) and, while its stream or an app it needs " +
			"isn't trusted, what those run: the same yes trusts them too. A prompt on events that can write is flagged: it " +
			"acts on outside data. One that relies on other " + edge.Nouns + " shows each that isn't trusted, whole, and the same yes trusts them " +
			"and what they need, without turning them on: the review names those that are paused, and --resume-all turns them on too. With --resume it also turns it on (as `" + edge.Tree + " resume` does), in the same yes: turning " +
			"an " + edge.Noun + " on is one step.",
		Example: "  " + product.Command + " " + edge.Tree + " trust digest --check --json   # review only\n" +
			"  " + product.Command + " " + edge.Tree + " trust digest --yes --resume    # trust it and turn it on\n" +
			"  " + product.Command + " " + edge.Tree + " trust digest --yes --resume-all  # and everything it needs that's paused",
		Args: cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			name := args[0]
			if err := g.check(client, name); err != nil {
				return err
			}
			r, err := client.ReviewTrust(engine.Hooks, name)
			if err != nil {
				return err
			}
			reviewed, err := client.ReviewView(name, r)
			if err != nil {
				return err
			}
			view := func() (any, error) {
				if check {
					return views.HookReview(reviewed, r.Unmet, time.Now()), nil
				}
				v, err := client.ReviewView(name, r)
				v.CheckedTools, v.ToolsError, v.Warnings = reviewed.CheckedTools, reviewed.ToolsError, reviewed.Warnings
				v.Resumed = (resume || all) && r.TurnOn.Resumes && v.Enabled
				return views.Hook(v, time.Now()), err
			}
			return trustFlow(cmd, client, engine.Hooks, name, r, trusting{yes: yes, check: check, resume: resume, all: all, what: " to run for real with this", view: view,
				describe: func() error {
					if err := inspectTrust(cmd, client, &reviewed); err != nil {
						return err
					}
					if !wantsJSON(cmd) {
						unmet := r.Unmet
						if all {
							unmet = r.UnmetOnceAllOn
						}
						showReview(cmd, views.HookReview(reviewed, unmet, time.Now()))
					}
					return nil
				}})
		}),
	})
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask (after reviewing what it can reach)")
	cmd.Flags().BoolVar(&check, "check", false, "only show what it can reach and what changed; trust nothing (frontends review with it, then trust with --yes)")
	cmd.Flags().BoolVar(&resume, "resume", false, "also turn it on, if it's off (turns it on in one step)")
	cmd.Flags().BoolVar(&all, "resume-all", false, "also turn it on, with everything it needs that's paused, such as the "+edge.Nouns+" it relies on")
	cmd.MarkFlagsMutuallyExclusive("check", "yes")
	cmd.MarkFlagsMutuallyExclusive("check", "resume", "resume-all")
	jsonFlag(cmd.Flags(), views.HookView{})
	return cmd
}

func inspectTrust(cmd *cobra.Command, client *engine.Client, v *engine.HookFacts) error {
	err := client.InspectTrust(cmd.Context(), v.Name, v)
	for _, d := range v.Dependencies {
		if d.Automation != nil && d.TrustedToo {
			err = errors.Join(err, inspectTrust(cmd, client, d.Automation))
		}
	}
	return err
}

type trusting struct {
	yes, check, resume, all bool
	what                    string
	view                    func() (any, error)
	describe                func() error
}

func (t trusting) turnsOn(r *engine.TrustReview) (on engine.TurningOn, question string) {
	resumes := (t.resume || t.all) && r.TurnOn.Resumes
	if resumes {
		on, question = engine.OnlyIt, views.Say(r.TurnOn.Resume)
	}
	if t.all && len(r.Paused) > 0 {
		on = engine.AllBelowToo
		below := "turn on " + strings.Join(r.Paused, ", ")
		if resumes {
			below += " too"
		}
		question = strings.TrimPrefix(question+", and "+below, ", and ")
	}
	return on, question
}

func trustFlow(cmd *cobra.Command, client *engine.Client, s engine.Store, name string, r *engine.TrustReview, t trusting) error {
	turning, turnsOn := t.turnsOn(r)
	resuming := turning != engine.OnlyTrust
	question := "Trust " + name + t.what
	if len(r.Also) > 0 {
		question = "Trust " + name + " and its " + strings.Join(r.Also, " and its ") + t.what
	}
	if resuming {
		question += ", and " + turnsOn
	}
	already := name + " is already trusted as it is now."
	emitView := func(text string) error {
		v, err := t.view()
		if err != nil {
			return err
		}
		return emit(cmd, v, text)
	}
	switch {
	case r.Trusted && !t.check && !resuming:
		return emitView(already)
	case r.Trusted && !t.check:
		if !wantsJSON(cmd) {
			fmt.Fprintln(cmd.OutOrStdout(), already)
		}
		question = strings.Replace(words.Capitalize(turnsOn), " it ", " "+name+" ", 1)
	default:
		if err := t.describe(); err != nil {
			return err
		}
		if t.check {
			note := "\nNothing trusted (--check only reviews)."
			if r.Trusted {
				note = "\nIt's trusted as it is now."
			}
			return emitView(note)
		}
		question = "\n" + question
	}
	if err := confirmTrust(cmd, t.yes, question+"?"); err != nil {
		return err
	}
	done, err := client.ApplyTrust(s, name, r, turning)
	if err != nil {
		return err
	}
	return emitView(views.Say(done))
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

func showReview(cmd *cobra.Command, out views.HookView) {
	showTrust(cmd, out)
	showTrusts(cmd, out.Review.Trusts)
	describeUnmet(cmd.OutOrStdout(), *out.Review)
}

func showTrusts(cmd *cobra.Command, trusts []views.DependencyRow) {
	w := cmd.OutOrStdout()
	for _, row := range trusts {
		if row.Stream != nil {
			continue
		}
		fmt.Fprintf(w, "\n%s is trusted with it. %s\n", row.Title, row.TrustedTooText)
		switch {
		case row.Automation != nil:
			showTrust(cmd, *row.Automation)
		case row.App != nil:
			describeExternalApp(cmd, *row.App)
		case row.Plugin != nil:
			describePlugin(w, *row.Plugin)
		case row.Dataset != nil:
			describeDataset(w, *row.Dataset)
		}
	}
}

func describeUnmet(w io.Writer, r views.ReviewView) {
	if len(r.Unmet) == 0 {
		return
	}
	fmt.Fprintf(w, "\n%s\n", r.UnmetTitle)
	for _, p := range r.Unmet {
		fmt.Fprintf(w, "  %s\n", problemSaid(p))
	}
}

func showTrust(cmd *cobra.Command, out views.HookView) {
	describeSurface(cmd, out)
	var held []views.DependencyRow
	var signIns []string
	for _, row := range out.Dependencies {
		if row.SignIn != nil && !row.SignIn.SignedIn {
			signIns = append(signIns, "`"+row.SignIn.Fix+"`")
		}
		if row.Off {
			held = append(held, row)
		}
	}
	if len(signIns) > 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "It needs signing in before it works: %s.\n", strings.Join(signIns, ", "))
	}
	describeHolds(cmd.OutOrStdout(), held)
	describePermissions(cmd.OutOrStdout(), out.Dependencies)
}

func describeHolds(w io.Writer, held []views.DependencyRow) {
	if len(held) == 0 {
		return
	}
	fmt.Fprintln(w, "It holds these apps closed while it runs (quitting them first, and opening them again after if they were running):")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, row := range held {
		d := row.App
		state := "not running"
		if d.Running {
			state = "running now: it's quit when this runs"
		}
		fmt.Fprintf(tw, "  %s\t%s\n", d.Name, state)
		for _, p := range d.Problems {
			fmt.Fprintf(tw, "  \t%s\n", problemSaid(p))
		}
	}
	_ = tw.Flush()
}

func describePermissions(w io.Writer, rows []views.DependencyRow) {
	var lines []string
	for _, row := range rows {
		if n := row.Permission; n != nil {
			line := fmt.Sprintf("  %s\t%s\t(%s)", n.Label, n.StateText, strings.Join(row.By, ", "))
			if n.Blocks {
				line += "\tfix: " + n.Fix
			}
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return
	}
	fmt.Fprintln(w, "It needs these permissions from the OS (it doesn't run while one isn't granted):")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, line := range lines {
		fmt.Fprintln(tw, line)
	}
	_ = tw.Flush()
}

func describeSurface(cmd *cobra.Command, out views.HookView) {
	w := cmd.OutOrStdout()
	if out.On != nil {
		describeEvents(w, out)
	}
	if out.Program != nil {
		describeProgram(w, out)
		return
	}
	fmt.Fprintf(w, "%s can reach:\n", out.Name)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	none := func(l []string) string {
		if len(l) == 0 {
			return "(none)"
		}
		return strings.Join(l, ", ")
	}
	var servers []string
	for _, row := range out.Dependencies {
		if row.Plugin != nil {
			servers = append(servers, row.Name)
		}
	}
	fmt.Fprintf(tw, "  servers\t%s\n", none(servers))
	if out.ToolsError != "" {
		fmt.Fprintf(tw, "  tools\t%s\t(couldn't check which write: %s)\n", none(out.Tools), out.ToolsError)
	} else {
		var writes, reads []string
		for _, t := range out.CheckedTools {
			switch {
			case t.Reads():
				reads = append(reads, t.Name)
			case t.Server == "":
				writes = append(writes, t.Name)
			default:
				writes = append(writes, t.Name+" ("+t.Server+")")
			}
		}
		fmt.Fprintf(tw, "  writes\t%s\n", none(writes))
		fmt.Fprintf(tw, "  reads\t%s\n", none(reads))
	}
	if len(out.BuiltinTools) > 0 {
		fmt.Fprintf(tw, "  built-in tools\t%s\n", none(out.BuiltinTools))
	}
	for _, f := range out.Fixed {
		fmt.Fprintf(tw, "  fixed\t%s is always %s: the model can't change it\n", f.Label, f.Text)
	}
	folder := out.Folder
	if folder == "" {
		folder = "(an empty temporary folder)"
	}
	fmt.Fprintf(tw, "  folder\t%s\n", folder)
	_ = tw.Flush()
	if len(out.Changes) > 0 {
		fmt.Fprintf(w, "\nSince you last trusted it, it %s.\n", strings.Join(out.Changes, "; "))
	}
}

func describeProgram(w io.Writer, out views.HookView) {
	if out.On != nil {
		fmt.Fprintln(w, "Trusting it lets it run:")
	} else {
		fmt.Fprintf(w, "%s is a program; trusting it lets it run:\n", out.Name)
	}
	describeRuns(w, out.Program, true, nil, out.Changes)
}

func describeRuns(w io.Writer, p *views.ProgramView, writes bool, events []views.StreamEvent, changes []string) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "  executable\t%s\n", p.Executable)
	fmt.Fprintf(tw, "  sha-256\t%s\n", p.Checksum)
	if writes {
		fmt.Fprintf(tw, "  writes\t%v\n", p.Writes)
	}
	if len(p.Args) > 0 {
		fmt.Fprintf(tw, "  arguments\t%s\n", strings.Join(p.Args, " "))
	}
	for _, s := range p.Secrets {
		fmt.Fprintf(tw, "  secret\t%s (as $%s)\n", s.Name, s.Env)
	}
	for _, e := range events {
		fmt.Fprintf(tw, "  event\t%s: %s\n", e.Type, e.Label)
	}
	_ = tw.Flush()
	if len(changes) > 0 {
		fmt.Fprintf(w, "Since you last trusted it, it %s.\n", strings.Join(changes, "; "))
	}
}

func describeEvents(w io.Writer, out views.HookView) {
	fmt.Fprintf(w, "%s runs on events: when %s", out.Name, out.On.String())
	if out.Batch {
		fmt.Fprint(w, ", in batches")
	}
	fmt.Fprintln(w, ".")
	for _, row := range out.Dependencies {
		switch wt := row.Stream; {
		case wt == nil:
		case wt.Trusted:
			fmt.Fprintf(w, "Its stream %s is trusted.\n", wt.Name)
		case !row.TrustedToo || wt.Program == nil:
			fmt.Fprintf(w, "Its stream %s can't be trusted: %s.\n", wt.Name, problemsSaid(wt.Problems))
		default:
			fmt.Fprintf(w, "Its stream %s isn't trusted: %s; trusting the "+edge.EventNoun+" trusts it too. It runs:\n", wt.Name, problemsSaid(wt.Problems))
			describeRuns(w, wt.Program, false, wt.Events, wt.Changes)
		}
	}

	for _, warn := range out.Warnings {
		fmt.Fprintf(w, "Warning: %s.\n", warn)
	}
	fmt.Fprintln(w)
}

func describePlugin(w io.Writer, out views.PluginView) {
	fmt.Fprintf(w, "Trusting the plugin %s lets it use:\n", out.Name)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, f := range out.Reach {
		fmt.Fprintf(tw, "  %s\t%s\n", strings.ToLower(f.Label), strings.ReplaceAll(f.Text, "\n", "\n  \t"))
	}
	fmt.Fprintf(tw, "  as\t%s\n", out.Path)
	_ = tw.Flush()
	if len(out.Changes) > 0 {
		fmt.Fprintf(w, "Since you last trusted it, it %s.\n", strings.Join(out.Changes, "; "))
	}
}
