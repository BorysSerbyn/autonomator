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
	var how views.HowDrawn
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
			"what tends it, what closes its loop, and the lines between them. evaluators, all's nodes drawn by how each one's " +
			"status is worked out: its state, the evaluators that hear it, and the way up to the app's, with the last changes that went through it. --hide and --show " +
			"pick the groups drawn. graph hides two at first: the internal ones (what's there without anything I installed) and the shared ones (what so many rely on that their lines swamp the drawing, such as the backend). loops shows only those two: on the graph, what a hidden node leads to hangs from what leads to it (a hidden remote takes its automations with it), and the legend still " +
			"lists its group, with the word --hide and --show take for it. evaluators leaves nothing out: a hidden group is one line, those two at first; --open names one thing to draw in full, and --tall draws it all for a narrow window. --local leaves out its " +
			"remotes, as serve does: only this core's own tree. Past validUntil the " +
			"daemon isn't responding; with graph, loops or evaluators there's no validUntil. --watch prints it " +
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
				return fmt.Errorf("--detail %q: one of minimum, tree, all, graph, loops, evaluators", detail)
			}
			if err := how.Check(v.Detail); err != nil {
				return err
			}
			if len(args) > 0 {
				if v.Detail == runstatus.DetailEvaluators {
					return errors.New("--detail evaluators draws the whole app: it goes with no name")
				}
				v.Head = args[0]
			}
			if watch && v.Check {
				return errors.New("--check and --watch don't go together")
			}
			if watch {
				return watchStatus(cmd.Context(), client, v, how, cmd.OutOrStdout())
			}
			facts, err := client.Status(cmd.Context(), v)
			if err != nil {
				return err
			}
			s := views.StatusAt(facts, v.Detail, how)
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
	cmd.Flags().StringVar(&detail, "detail", string(runstatus.DetailTree), "how much to show: minimum, tree, all, graph, loops or evaluators")
	cmd.Flags().StringSliceVar(&how.Hide, "hide", nil, "with --detail graph or loops, a group not to draw, by its word in the legend, or with evaluators one to draw as a single line (repeatable)")
	cmd.Flags().StringSliceVar(&how.Show, "show", nil, "with --detail graph, loops or evaluators, a group hidden by default to draw, by its word in the legend (repeatable)")
	cmd.Flags().StringVar(&how.Open, "open", "", "with --detail evaluators, the thing to draw with each of its pieces of state and evaluators by name, by its key in nodes")
	cmd.Flags().BoolVar(&how.Tall, "tall", false, "with --detail evaluators, draw it for a narrow window, such as a phone's: its lines further apart, with larger names above them")
	cmd.Flags().BoolVar(&local, "local", false, "only this core's own tree, not its remotes'")
	hideFromTools(cmd, "watch")
	keepFromMCP(cmd, "hide")
	keepFromMCP(cmd, "show")
	keepFromMCP(cmd, "local")
	keepFromMCP(cmd, "open")
	keepFromMCP(cmd, "tall")
	offerToMCP(cmd, "detail", string(runstatus.DetailMinimum), string(runstatus.DetailTree), string(runstatus.DetailAll))
	jsonFlag(cmd.Flags(), runstatus.Status{})
	return mcpTool(served(cmd, true, "detail", "hide", "show", "open", "tall"))
}

func watchStatus(ctx context.Context, client *engine.Client, v engine.StatusQuery, h views.HowDrawn, w io.Writer) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	shown := views.StatusesAt(v.Detail, h)
	return client.WatchStatus(ctx, v, func(s *engine.StatusFacts) {
		b, err := json.Marshal(shown(s))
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
