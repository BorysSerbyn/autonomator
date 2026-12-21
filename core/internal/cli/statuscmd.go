package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func newStatusCmd() *cobra.Command {
	var watch, check, local bool
	var detail string
	var hiding views.Hiding
	cmd := &cobra.Command{
		Use:     "status [<name>]",
		Aliases: []string{formerCheck},
		Short:   "Show the status of the app, or of one thing in it, and of what's below it",
		Long: "The status the daemon judges, of the app or of the thing named (an " + edge.Noun + ", a remote, a sign-in, a " +
			"permission, a plugin, a stream: its name, or its kind and name as in nodes, like sign-in:google) and " +
			"everything below it. Health, the head's and each node's, is its status, what it passes up, itself and below: error " +
			"(something's wrong), attention (nothing is, but something waits for me: a notification to acknowledge, gaps to " +
			"catch up), ok, or none (it's off: paused, or nothing below it on). Idling is false while a run of an " + edge.Noun + " at or below it " +
			"goes or waits its turn. --detail picks how much: minimum, its node alone, with its status and a summary; tree, also " +
			"every node below it, each with its status, its summary and the keys of the nodes directly below it; line, " +
			"its status and a line for each " + edge.Noun + " and remote below; problems (the default), also every problem " +
			"below, each once, with its fix; all, also every node below, each with its status, its summary, its own problems, the " +
			"problems below it that reach it and what below it stops it; graph, all's nodes each also drawn (its icon, its place, a label and a summary for pointing at it, " +
			"the route of each edge down from it), the drawing's size and a legend of the groups in it. --hide and --show " +
			"pick the groups drawn, from a default that hides the app's own machinery and the kindless: what a hidden node leads to hangs from what leads to it, and the legend still " +
			"lists its group, with the word --hide and --show take for it. --local leaves out its " +
			"remotes, as serve does: only this core's own tree. Past validUntil the " +
			"daemon isn't responding; with all and graph there's no validUntil. --watch prints it " +
			"again, one JSON line each time it changes, until stopped (frontends follow it so). --check has the daemon check " +
			"everything again first (every sign-in, permission, server, the backend, …) and fails if any problem is an error; " +
			"attention ones (a notification waiting, gaps to catch up) don't make it fail. " + formerCheck + " is its former name.",
		Annotations: readOnly(),
		Args:        cobra.MaximumNArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			v := engine.StatusQuery{Detail: runstatus.Detail(detail), Check: check || cmd.CalledAs() == formerCheck, Own: local}
			if !slices.Contains(runstatus.Details, v.Detail) {
				return fmt.Errorf("--detail %q: one of minimum, tree, line, problems, all, graph", detail)
			}
			if err := hiding.Check(v.Detail); err != nil {
				return err
			}
			if len(args) > 0 {
				v.Head = args[0]
			}
			if watch && v.Check {
				return errors.New("--check and --watch don't go together")
			}
			if watch {
				return watchStatus(cmd.Context(), a, v, hiding, cmd.OutOrStdout())
			}
			s, err := a.Status(cmd.Context(), v)
			if err != nil {
				return err
			}
			s = views.StatusAt(s, v.Detail, hiding)
			if wantsJSON(cmd) {
				err = writeJSON(cmd.OutOrStdout(), s)
			} else {
				printStatus(cmd.OutOrStdout(), s, v.Detail)
			}
			if err != nil || !v.Check {
				return err
			}
			return failedCheck(s)
		}),
	}
	cmd.Flags().BoolVar(&watch, "watch", false, "print it again, as one JSON line, each time it changes (until stopped)")
	cmd.Flags().BoolVar(&check, "check", false, "check everything again first, and fail if a problem is an error")
	cmd.Flags().StringVar(&detail, "detail", string(runstatus.DetailProblems), "how much to show: minimum, tree, line, problems, all or graph")
	cmd.Flags().StringSliceVar(&hiding.Hide, "hide", nil, "with --detail graph, a group not to draw, by its word in the legend (repeatable)")
	cmd.Flags().StringSliceVar(&hiding.Show, "show", nil, "with --detail graph, a group hidden by default to draw, by its word in the legend (repeatable)")
	cmd.Flags().BoolVar(&local, "local", false, "only this core's own tree, not its remotes'")
	hideFromTools(cmd, "watch")
	keepFromMCP(cmd, "hide")
	keepFromMCP(cmd, "show")
	keepFromMCP(cmd, "local")
	offerToMCP(cmd, "detail", string(runstatus.DetailMinimum), string(runstatus.DetailTree), string(runstatus.DetailLine), string(runstatus.DetailProblems), string(runstatus.DetailAll))
	jsonFlag(cmd.Flags(), runstatus.Status{})
	return mcpTool(served(cmd, true, "detail", "hide", "show"))
}

func watchStatus(ctx context.Context, a *engine.App, v engine.StatusQuery, h views.Hiding, w io.Writer) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	return a.WatchStatus(ctx, v, func(s *runstatus.Status) {
		b, err := json.Marshal(views.StatusAt(s, v.Detail, h))
		if err == nil {
			_, err = w.Write(append(b, '\n'))
		}
		if err != nil {
			stop()
		}
	})
}

func failedCheck(s *runstatus.Status) error {
	n := 0
	for _, r := range s.Reasons {
		if r.Health == runstatus.HealthError {
			n++
		}
	}
	switch n {
	case 0:
		return nil
	case 1:
		return reported(errors.New("1 problem"))
	}
	return reported(fmt.Errorf("%d problems", n))
}

func severityMark(h runstatus.Health) string {
	if h == runstatus.HealthError {
		return "✗"
	}
	return "!"
}

func entryLine(e runstatus.Entry) string {
	if rest, ok := strings.CutPrefix(e.Summary, strings.TrimPrefix(e.Name, e.Remote+":")); ok && (strings.HasPrefix(rest, " ") || strings.HasPrefix(rest, ": ")) {
		return e.Name + rest
	}
	return e.Name + ": " + e.Summary
}

func printStatus(w io.Writer, s *runstatus.Status, detail runstatus.Detail) {
	if detail == runstatus.DetailMinimum || detail == runstatus.DetailTree {
		printTree(w, s.Nodes)
		return
	}
	if s.Summary != "" {
		fmt.Fprintf(w, "%s: %s\n", s.Health, s.Summary)
	} else {
		fmt.Fprintln(w, s.Health)
	}
	if detail == runstatus.DetailLine {
		for _, e := range s.Entries {
			fmt.Fprintln(w, "-", entryLine(e))
		}
	}
	for _, r := range s.Reasons {
		fmt.Fprintln(w, severityMark(r.Health), r.Text)
		if r.Fix != "" {
			fmt.Fprintf(w, "    fix: %s\n", r.Fix)
		}
	}
	for _, r := range s.Entries {
		if c := r.CatchingUp; c != nil {
			fmt.Fprintf(w, "%s: catching up, %d done, %d failed, %d to go\n", r.Name, c.Done, c.Failed, c.Left)
		}
	}
	for _, n := range s.Nodes {
		held := ""
		if n.Held {
			held = " (held)"
		}
		fmt.Fprintf(w, "%s: %s%s\n", n.Key, n.Health, held)
		for _, p := range n.Problems {
			fmt.Fprintf(w, "    %s: %s\n", p.Health, p.Text)
		}
		if len(n.Unmet) > 0 {
			fmt.Fprintf(w, "    stopped by: %s\n", strings.Join(n.Unmet, ", "))
		}
	}
}

func healthMark(h runstatus.Health) string {
	switch h {
	case runstatus.HealthError:
		return "✗"
	case runstatus.HealthAttention:
		return "!"
	case runstatus.HealthOK:
		return "✓"
	}
	return "·"
}

func printTree(w io.Writer, nodes []runstatus.Node) {
	if len(nodes) == 0 {
		return
	}
	byKey, printed := map[string]runstatus.Node{}, map[string]bool{}
	for _, n := range nodes {
		byKey[n.Key] = n
	}
	var down func(n runstatus.Node, depth int)
	down = func(n runstatus.Node, depth int) {
		printed[n.Key] = true
		line := strings.Repeat("  ", depth) + healthMark(n.Status.Health) + " " + n.Key + ": " + n.Summary
		if !n.Status.Idling {
			line += " (running)"
		}
		fmt.Fprintln(w, line)
		for _, key := range n.Below {
			if b, ok := byKey[key]; ok && !printed[key] {
				down(b, depth+1)
			}
		}
	}
	down(nodes[0], 0)
	if h := nodes[0].Status.Health; h == runstatus.HealthError || h == runstatus.HealthAttention {
		fmt.Fprintf(w, "what's wrong, and how to fix it: %s\n", views.Say(said.T(said.Cmd(formerCheck))))
	}
}
