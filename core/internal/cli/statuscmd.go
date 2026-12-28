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
		Long: "The status the daemon judges, as a tree: of the app, or of the thing named (an " + edge.Noun + ", a remote, a sign-in, a " +
			"permission, a plugin, a stream: its name, or its kind and name as in nodes, like sign-in:google) and " +
			"everything below it. Each node has a status: its health, the worst of what it passes up, itself and below: error " +
			"(something's wrong), attention (nothing is, but something waits for me: a notification to acknowledge, gaps to " +
			"catch up), ok, or none (it's off: paused, or nothing below it on); and idling, false while a run of an " + edge.Noun + " at or below it " +
			"goes or waits its turn. A node with nothing wrong of its own is red when something below it is. --detail picks how much: minimum, " +
			"the node asked about alone, with its status and a summary; tree (the default), also every node below it, each with its status, " +
			"its summary and the keys of the nodes directly below it; all, also each node's own problems, each with its fix, and the " +
			"problems below it that reach it, and in --json what tends it (each check and fix in force, what it does and what triggers it, whether or not one fails) and whether it judges itself; graph, all's nodes each also drawn (its icon, its place, a label and a summary for pointing at it, " +
			"the route of each edge down from it), the drawing's size and a legend of the groups in it; loops, all's nodes drawn by how each is checked and kept instead: " +
			"what tends it, what closes its loop, and the lines between them. --hide and --show " +
			"pick the groups drawn. graph hides two at first: the internal ones (what's there without anything I installed) and the shared ones (what so many rely on that their lines swamp the drawing, such as the backend). loops shows only those two: on the graph, what a hidden node leads to hangs from what leads to it (a hidden remote takes its automations with it), and the legend still " +
			"lists its group, with the word --hide and --show take for it. --local leaves out its " +
			"remotes, as serve does: only this core's own tree. Past validUntil the " +
			"daemon isn't responding; with graph or loops there's no validUntil. --watch prints it " +
			"again, one JSON line each time it changes, until stopped (frontends follow it so). --check has the daemon check " +
			"everything again first (every sign-in, permission, server, the backend, …), shows all unless --detail says otherwise, and fails if " +
			"what was asked about is error; attention (a notification waiting, gaps to catch up) doesn't make it fail. " + formerCheck + " is status --check.",
		Annotations: readOnly(),
		Args:        cobra.MaximumNArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			v := engine.StatusQuery{Detail: runstatus.Detail(detail), Check: check || cmd.CalledAs() == formerCheck, Own: local}
			if v.Check && !cmd.Flags().Changed("detail") {
				v.Detail = runstatus.DetailAll
			}
			if !slices.Contains(runstatus.Details, v.Detail) {
				return fmt.Errorf("--detail %q: one of minimum, tree, all, graph, loops", detail)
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
				return watchStatus(cmd.Context(), client, v, hiding, cmd.OutOrStdout())
			}
			s, err := client.Status(cmd.Context(), v)
			if err != nil {
				return err
			}
			s = views.StatusAt(s, v.Detail, hiding)
			if wantsJSON(cmd) {
				err = writeJSON(cmd.OutOrStdout(), s)
			} else {
				printTree(cmd.OutOrStdout(), s.Nodes)
			}
			if err != nil || !v.Check {
				return err
			}
			return failedCheck(s)
		}),
	}
	cmd.Flags().BoolVar(&watch, "watch", false, "print it again, as one JSON line, each time it changes (until stopped)")
	cmd.Flags().BoolVar(&check, "check", false, "check everything again first, and fail if a problem is an error")
	cmd.Flags().StringVar(&detail, "detail", string(runstatus.DetailTree), "how much to show: minimum, tree, all, graph or loops")
	cmd.Flags().StringSliceVar(&hiding.Hide, "hide", nil, "with --detail graph or loops, a group not to draw, by its word in the legend (repeatable)")
	cmd.Flags().StringSliceVar(&hiding.Show, "show", nil, "with --detail graph or loops, a group hidden by default to draw, by its word in the legend (repeatable)")
	cmd.Flags().BoolVar(&local, "local", false, "only this core's own tree, not its remotes'")
	hideFromTools(cmd, "watch")
	keepFromMCP(cmd, "hide")
	keepFromMCP(cmd, "show")
	keepFromMCP(cmd, "local")
	offerToMCP(cmd, "detail", string(runstatus.DetailMinimum), string(runstatus.DetailTree), string(runstatus.DetailAll))
	jsonFlag(cmd.Flags(), runstatus.Status{})
	return mcpTool(served(cmd, true, "detail", "hide", "show"))
}

func watchStatus(ctx context.Context, client *engine.Client, v engine.StatusQuery, h views.Hiding, w io.Writer) error {
	shown := views.StatusesAt(v.Detail, h)
	return eachOnALine(ctx, w, func(ctx context.Context, print func(any)) error {
		return client.WatchStatus(ctx, v, func(s *runstatus.Status) { print(shown(s)) })
	})
}

func eachOnALine(ctx context.Context, w io.Writer, watch func(ctx context.Context, print func(any)) error) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	return watch(ctx, func(is any) {
		b, err := json.Marshal(is)
		if err == nil {
			_, err = w.Write(append(b, '\n'))
		}
		if err != nil {
			stop()
		}
	})
}

func failedCheck(s *runstatus.Status) error {
	head := s.Head()
	if head.Status.Health != runstatus.HealthError {
		return nil
	}
	n := 0
	for _, r := range s.Reaching() {
		if r.Health == runstatus.HealthError {
			n++
		}
	}
	if n > 1 {
		return reported(fmt.Errorf("%d problems", n))
	}
	return reported(errors.New(head.Summary))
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
		for _, p := range n.Problems {
			fmt.Fprintln(w, strings.Repeat("  ", depth+2)+healthMark(p.Health), p.Text)
			if p.Fix != "" {
				fmt.Fprintf(w, "%s  fix: %s\n", strings.Repeat("  ", depth+2), p.Fix)
			}
		}
		for _, key := range n.Below {
			if b, ok := byKey[key]; ok && !printed[key] {
				down(b, depth+1)
			}
		}
	}
	down(nodes[0], 0)
	if h := nodes[0].Status.Health; (h == runstatus.HealthError || h == runstatus.HealthAttention) && nodes[0].Problems == nil && nodes[0].ProblemsBelow == nil {
		fmt.Fprintf(w, "what's wrong, and how to fix it: %s\n", views.Say(said.T(said.Cmd(formerCheck))))
	}
}
