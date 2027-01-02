package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func newStatusCmd() *cobra.Command {
	var watch, check, local, questions bool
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
			"problems below it that reach it, and in --json without --watch what tends it (each check and fix in force, what it does and what triggers it, whether or not one fails) and whether it judges itself; graph, all's nodes each also drawn (its icon, its place, a label and a summary for pointing at it, " +
			"the route of each edge down from it), the drawing's size and a legend of the groups in it; loops, all's nodes drawn by how each is checked and kept instead: " +
			"what tends it, what closes its loop, and the lines between them. evaluators, how each thing that's followed (the status first of all) is " +
			"worked out: the state, the evaluators that hear it, and what's shown in the end, with the last changes that went through it. automations, how each " + edge.Noun + " comes to run: the streams it hears, the hooks that hand its jobs to the dispatcher, and which jobs run and which wait. main-loop, how the app works, as one loop, in two views and each moment from the one to the other. These three are drawn for a room of --width by --height: " +
			"--graph names which one of the first two, all of them in one without it, --open what's opened in it, and --change which of the evaluators' changes it shows. --hide and --show " +
			"pick the groups graph and loops draw. graph hides two at first: the internal ones (what's there without anything I installed) and the shared ones (what so many rely on that their lines swamp the drawing, such as a provider). loops shows only those two: on the graph, what a hidden node leads to hangs from what leads to it (a hidden remote takes its automations with it), and the legend still " +
			"lists its group, with the word --hide and --show take for it. --local leaves out its " +
			"remotes, as serve does: only this core's own tree. An " + edge.Noun + "'s history says nothing while all is well: only loops " +
			"lists it then, or asking for it by its key. Past validUntil the " +
			"daemon isn't responding; with graph, main-loop, loops, evaluators or automations there's no validUntil. --watch prints it " +
			"again, one JSON line each time it changes, until stopped (frontends follow it so). --check has the daemon check " +
			"everything again first (every sign-in, permission, server, provider, …), shows all unless --detail says otherwise, and fails if " +
			"what was asked about is error; attention (a notification waiting, gaps to catch up) doesn't make it fail. " + formerCheck + " is status --check.",
		Annotations: readOnly(),
		Args:        cobra.MaximumNArgs(1),
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, args []string) error {
			v := engine.StatusQuery{Detail: runstatus.Detail(detail), Check: check || cmd.CalledAs() == formerCheck, Own: local}
			if v.Check && !cmd.Flags().Changed("detail") {
				v.Detail = runstatus.DetailAll
			}
			if !slices.Contains(runstatus.Details, v.Detail) {
				return fmt.Errorf("--detail %q: one of minimum, tree, all, graph, main-loop, loops, evaluators, automations", detail)
			}
			if len(args) > 0 {
				if v.Detail.DrawnForARoom() {
					return fmt.Errorf("--detail %s draws the whole app: it goes with no name", detail)
				}
				v.Head = args[0]
			}
			if watch && v.Check {
				return errors.New("--check and --watch don't go together")
			}
			if questions && (!watch || !v.Detail.DrawnForARoom()) {
				return errors.New("--questions goes with --watch and --detail evaluators, automations or main-loop")
			}
			if questions {
				if !reflect.DeepEqual(how, views.HowDrawn{}) {
					return errors.New("--questions reads what to draw from stdin: it goes without --graph, --open, --change, --width, --height, --hide and --show")
				}
				return answerQuestions(cmd.Context(), client, v, cmd.InOrStdin(), cmd.OutOrStdout())
			}
			if err := how.Check(v.Detail); err != nil {
				return err
			}
			if watch {
				return watchStatus(cmd.Context(), client, v, how, cmd.OutOrStdout())
			}
			facts, err := client.Status(cmd.Context(), v)
			if err != nil {
				return err
			}
			s := views.StatusAt(facts, v.Detail, how)
			switch {
			case wantsJSON(cmd):
				err = writeJSON(cmd.OutOrStdout(), s)
			case s.Graph != nil && s.Graph.MainLoop != nil:
				fmt.Fprintln(cmd.OutOrStdout(), s.Graph.MainLoop.Says)
			default:
				printTree(cmd.OutOrStdout(), s.Nodes)
			}
			if err != nil || !v.Check {
				return err
			}
			return failedCheck(s)
		}),
	}
	watchFlag(cmd, &watch)
	cmd.Flags().BoolVar(&check, "check", false, "check everything again first, and fail if a problem is an error")
	cmd.Flags().StringVar(&detail, "detail", string(runstatus.DetailTree), "how much to show: minimum, tree, all, graph, main-loop, loops, evaluators or automations")
	cmd.Flags().StringSliceVar(&how.Hide, "hide", nil, "with --detail graph or loops, a group not to draw, by its word in the legend (repeatable)")
	cmd.Flags().StringSliceVar(&how.Show, "show", nil, "with --detail graph or loops, a group hidden by default to draw, by its word in the legend (repeatable)")
	asked := &how.Followed
	cmd.Flags().StringArrayVar(&asked.Open, "open", nil, "with --detail evaluators or automations, what to draw opened, by the words the drawing gives (repeatable)")
	cmd.Flags().StringVar(&asked.Graph, "graph", "", "with --detail evaluators, which of the things that are followed to draw the graph of, by its word in the legend, and with automations, the name of one (default: all of them in one)")
	cmd.Flags().StringVar(&asked.Change, "change", "", "with --detail evaluators, the change to show, by its key (default: the last one that got to what the graph is of)")
	cmd.Flags().IntVar(&asked.Width, "width", 0, "with --detail evaluators, automations or main-loop, how wide the room for it is")
	cmd.Flags().IntVar(&asked.Height, "height", 0, "with --detail evaluators, automations or main-loop, how high the room for it is")
	cmd.Flags().BoolVar(&questions, "questions", false, "with --watch and --detail evaluators, automations or main-loop, read what to draw from stdin, a JSON line each time it's something else")
	cmd.Flags().BoolVar(&local, "local", false, "only this core's own tree, not its remotes'")
	keepFromMCP(cmd, "hide")
	keepFromMCP(cmd, "show")
	keepFromMCP(cmd, "local")
	for _, flag := range []string{"open", "graph", "change", "width", "height", "questions"} {
		keepFromMCP(cmd, flag)
	}
	offerToMCP(cmd, "detail", string(runstatus.DetailMinimum), string(runstatus.DetailTree), string(runstatus.DetailAll))
	jsonFlag(cmd.Flags(), runstatus.Status{})
	return mcpTool(served(cmd, true, "detail", "hide", "show", "open", "graph", "change", "width", "height"))
}

func watchStatus(ctx context.Context, client *engine.Client, v engine.StatusQuery, h views.HowDrawn, w io.Writer) error {
	shown := views.StatusesAt(v.Detail, h)
	ctx, say := eachOnALine(ctx, w)
	return client.WatchStatus(ctx, v, func(s *engine.StatusFacts) { say(shown(s)) })
}

func answerQuestions(ctx context.Context, client *engine.Client, v engine.StatusQuery, r io.Reader, w io.Writer) error {
	ctx, say := eachOnALine(ctx, w)
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var mu sync.Mutex
	drawn := views.DrawnForARoom(v.Detail)
	var draw func(runstatus.FollowedAsked) *runstatus.Status
	var asked *runstatus.FollowedAsked
	answer := func(with func()) {
		mu.Lock()
		defer mu.Unlock()
		if with(); draw != nil && asked != nil {
			say(draw(*asked))
		}
	}
	go func() {
		for questions := json.NewDecoder(r); ; {
			var next runstatus.FollowedAsked
			err := questions.Decode(&next)
			if err == nil {
				err = views.CheckFollowed(v.Detail, next)
			}
			if errors.Is(err, io.EOF) {
				stop(context.Canceled)
				return
			}
			if err != nil {
				stop(fmt.Errorf("what to draw: %w", err))
				return
			}
			answer(func() { asked = &next })
		}
	}()
	return client.WatchStatus(ctx, v, func(s *engine.StatusFacts) {
		answer(func() { draw = drawn(s) })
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
