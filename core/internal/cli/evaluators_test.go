package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestWatchingTheEvaluatorsShowsWhatEachChangeWentThrough(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	r, w := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_ = watchStatus(ctx, a.Client, engine.StatusQuery{Detail: runstatus.DetailEvaluators}, views.HowDrawn{}, w)
		_ = w.Close()
	}()
	lines := bufio.NewReader(r)
	paused := func() (is runstatus.Status, changes []runstatus.Change) {
		t.Helper()
		must(t, json.Unmarshal(ok(lines.ReadBytes('\n'))(t), &is))
		for _, c := range is.Graph.Evaluators.Changes {
			if c.Name == "standup" && c.What == "whether it's paused" {
				changes = append(changes, c)
			}
		}
		return is, changes
	}
	_, before := paused()
	mustCLI(t, cfg, "routines", "pause", "standup")
	var is runstatus.Status
	var after []runstatus.Change
	for len(after) == len(before) {
		is, after = paused()
	}
	c, drawing := after[0], is.Graph.Evaluators
	if says := drawing.Ran; says.New == "" || says.Same == "" || says.Not == "" {
		t.Errorf("an evaluator that's pointed at says of the last change %+v", says)
	}
	if c.Quiet || c.New == "" || c.Key == "" || !strings.Contains(c.Took, " evaluators ran, in ") || !slices.Equal(c.Play.State, []string{"state of automation:standup"}) {
		t.Fatalf("pausing it went through as %+v", c)
	}
	if !slices.ContainsFunc(c.Play.Ends, func(e runstatus.Arrival) bool { return e.Key == "log status changes" }) {
		t.Errorf("the log told of it, and it's shown reaching only %+v", c.Play.Ends)
	}
	done := map[string]int{"state of automation:standup": 0}
	for _, f := range c.Play.Fills {
		done[f.Evaluator] = f.To
	}
	for _, s := range c.Play.Statuses {
		done[s.Key] = s.At
	}
	changed := drawing.State[slices.IndexFunc(drawing.State, func(m runstatus.Mark) bool { return m.Key == c.Play.State[0] })]
	for _, l := range c.Play.Lights {
		if !slices.Contains(changed.Joined, l.Line) || !slices.Contains(c.Play.Steps, l.From) || !slices.Contains(c.Play.Turns, l.To) {
			t.Errorf("a light at %d to %d runs along line %d, and what changed is joined to %d, shown at the steps %d and turning at %d", l.From, l.To, l.Line, changed.Joined, c.Play.Steps, c.Play.Turns)
		}
		line := drawing.Lines[l.Line]
		if at, reached := done[line.From]; !reached || l.From < at || l.To <= l.From || l.To > c.Play.Took {
			t.Errorf("a light leaves %q at %d, which was done at %d (reached: %t), and arrives at %d", line.From, l.From, at, reached, l.To)
		}
		if at, reached := done[line.To]; reached && at < l.To {
			t.Errorf("%q was done at %d, before the light from %q at %d", line.To, at, line.From, l.To)
		}
	}
	if done["automation:standup"] == 0 || done["core"] <= done["automation:standup"] {
		t.Errorf("it reached the status of standup at %d and the app's at %d", done["automation:standup"], done["core"])
	}
	mustCLI(t, cfg, "automations", "delete", "standup")
	hasStandup := func(n runstatus.Node) bool { return n.Key == "automation:standup" }
	isThePause := func(is runstatus.Change) bool { return is.Key == c.Key }
	for slices.ContainsFunc(is.Nodes, hasStandup) || slices.ContainsFunc(is.Graph.Evaluators.Changes, isThePause) {
		is, _ = paused()
	}
}

func TestTheEvaluatorsAreDrawnApartAndInPlainWords(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	enginetest.AddStream(t, a, "cal", "executable: ./watch\nmode: poll\n", "true\n", true)
	all := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "evaluators", "--show", "internal", "--show", "shared")
	drawings := [][]string{{}, {"--tall"}, {"--hide", "automation"}}
	for _, n := range all.Nodes[1:] {
		drawings = append(drawings, []string{"--show", "internal", "--show", "shared", "--open", n.Key})
	}
	for _, how := range drawings {
		s := cliJSON[runstatus.Status](t, cfg, append([]string{"status", "--detail", "evaluators"}, how...)...)
		drawn := s.Graph.Evaluators
		marks := slices.Concat(drawn.State, drawn.Each, drawn.Ends)
		for _, m := range drawn.State {
			if part := m.Key[strings.LastIndex(m.Key, ": ")+2:]; m.Label == part && !strings.Contains(part, " ") {
				t.Errorf("%q has no plain name", m.Key)
			}
		}
		for _, n := range s.Nodes {
			if n.Drawn == nil {
				t.Fatalf("%q leaves out %s", how, n.Key)
			}
			marks = append(marks, runstatus.Mark{Key: n.Key, X: n.Drawn.X, Y: n.Drawn.Y, Width: n.Drawn.Size, Height: n.Drawn.Size})
		}
		named := map[string]bool{"": true}
		for i, m := range marks {
			named[m.Key] = true
			if m.X < m.Width/2 || m.Y < m.Height/2 || m.X+m.Width/2 > s.Graph.Width || m.Y+m.Height/2 > s.Graph.Height {
				t.Errorf("%q draws %s outside", how, m.Key)
			}
			for _, o := range marks[i+1:] {
				if m.Key == o.Key || max(m.X-o.X, o.X-m.X) < (m.Width+o.Width)/2 && max(m.Y-o.Y, o.Y-m.Y) < (m.Height+o.Height)/2 {
					t.Errorf("%q draws %s over %s", how, m.Key, o.Key)
				}
			}
		}
		for _, l := range drawn.Lines {
			if !named[l.From] || !named[l.To] {
				t.Errorf("%q draws a line from %q to %q, which aren't both there", how, l.From, l.To)
			}
		}
	}
	cliFails(t, cfg, "goes with no name", "status", "stream:cal", "--detail", "evaluators")
	cliFails(t, cfg, "go with --detail evaluators", "status", "--detail", "graph", "--tall")
}

func TestEveryGraphOfWhatsFollowedIsDrawnForItsRoom(t *testing.T) {
	for name, automations := range map[string]map[string]string{"none": nil, "some": {"standup": "queue", "backup": "queue", "mail": "queue"}} {
		t.Run(name, func(t *testing.T) {
			a := enginetest.Fixture(t, automations, nil)
			cfg := a.Layout.Config()
			enginetest.Daemon(t, cfg)
			if automations != nil {
				enginetest.AddStream(t, a, "cal", "executable: ./watch\nmode: poll\n", "true\n", true)
			}
			ask := asking(t, a)
			for _, room := range [][2]float64{{340, 300}, {390, 690}, {759, 723}, {1439, 930}} {
				everything := ask(runstatus.FollowedAsked{Width: room[0], Height: room[1]})
				if len(everything.Graphs) != 9 {
					t.Fatalf("the legend holds %d graphs", len(everything.Graphs))
				}
				for _, g := range everything.Graphs {
					next := []runstatus.FollowedAsked{g.Press}
					for opened := range 4 {
						if len(next) == 0 {
							break
						}
						asked := next[0]
						asked.Width, asked.Height = room[0], room[1]
						drawing := ask(asked)
						holdsTogether(t, drawing)
						next = nil
						for _, r := range drawing.Rows {
							if r.Press != nil && !r.Open {
								next = append(next, *r.Press)
							}
						}
						next = next[min(opened, len(next)):]
					}
				}
			}
		})
	}
}

func holdsTogether(t *testing.T, d *runstatus.Followed) {
	t.Helper()
	named := map[string]runstatus.FollowedMark{}
	for _, m := range d.Marks {
		if _, twice := named[m.Key]; twice || m.Key == "" {
			t.Errorf("%+v draws %q twice", d.Asked, m.Key)
		}
		if named[m.Key] = m; m.X-m.Width/2 < -1 || m.X+m.Width/2 > d.Page.Drawing.Width+1 || m.Y-m.Height/2 < -1 {
			t.Errorf("%+v draws %q outside, at %g, %g and %g wide", d.Asked, m.Key, m.X, m.Y, m.Width)
		}
		if part := m.Key[strings.LastIndex(m.Key, ": ")+1:]; m.Kind == "state" && strings.EqualFold(" "+m.Label, part) && !strings.Contains(m.Label, " ") {
			t.Errorf("%q has no plain name", m.Key)
		}
	}
	for _, l := range d.Lines {
		if named[l.From].Key == "" || named[l.To].Key == "" || len(l.Points) < 2 {
			t.Errorf("%+v draws a line from %q to %q along %d points", d.Asked, l.From, l.To, len(l.Points))
		}
	}
	if d.Shown == nil {
		return
	}
	for _, l := range d.Shown.Play.Lights {
		if l.Line >= len(d.Lines) || l.To <= l.From || l.To > d.Shown.Play.Took {
			t.Errorf("%+v has a light along line %d of %d, from %d to %d of %d", d.Asked, l.Line, len(d.Lines), l.From, l.To, d.Shown.Play.Took)
		}
	}
	for _, f := range d.Shown.Play.Fills {
		if named[f.Mark].Key == "" {
			t.Errorf("%+v fills %q, which isn't there", d.Asked, f.Mark)
		}
	}
}

func TestAChangeIsFollowedToWhatItReaches(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	ask := asking(t, a)
	room := runstatus.FollowedAsked{Width: 759, Height: 723}
	ask(room)
	mustCLI(t, cfg, "routines", "pause", "standup")
	var paused runstatus.FollowedChange
	for size := 760.0; paused.Key == ""; size++ {
		room.Width = size
		for _, c := range ask(room).Changes.Each {
			if c.Name == "standup" && c.What == "whether it's paused" {
				paused = c
			}
		}
	}
	for _, graph := range []string{engine.EndStatus, engine.EndAutomations} {
		d := ask(runstatus.FollowedAsked{Graph: graph, Change: paused.Key, Width: 759, Height: 723})
		is := d.Shown
		if is == nil || is.Key != paused.Key {
			t.Fatalf("asked for the pause, %s shows %+v", graph, is)
		}
		if !slices.ContainsFunc(is.Play.Graphs, func(g runstatus.FollowedArrival) bool { return g.Key == engine.EndAutomations && !g.Same }) {
			t.Errorf("the pause changed the automations, and %s shows it reaching %+v", graph, is.Play.Graphs)
		}
		reached := map[string]int{}
		for _, key := range is.Play.State {
			reached[key] = 0
		}
		for _, f := range is.Play.Fills {
			reached[f.Mark] = f.To
		}
		for _, l := range is.Play.Lights {
			if at, was := reached[d.Lines[l.Line].From]; was && l.From < at {
				t.Errorf("in %s a light leaves %q at %d, which was done at %d", graph, d.Lines[l.Line].From, l.From, at)
			}
		}
		if len(reached) < 2 || len(is.Play.Lights) == 0 {
			t.Errorf("%s shows the pause as %+v", graph, is.Play)
		}
	}
}

func asking(t *testing.T, a *engine.CommandsOwn) func(runstatus.FollowedAsked) *runstatus.Followed {
	t.Helper()
	questions, asks := io.Pipe()
	answers, w := io.Pipe()
	ended := make(chan error, 1)
	go func() {
		ended <- answerQuestions(context.Background(), a.Client, engine.StatusQuery{Detail: runstatus.DetailEvaluators}, questions, w)
		_ = w.Close()
	}()
	lines := bufio.NewReader(answers)
	t.Cleanup(func() {
		_ = asks.Close()
		_, _ = io.Copy(io.Discard, lines)
		if err := <-ended; err != nil {
			t.Errorf("once there's nothing more to ask, it ends with %v", err)
		}
	})
	return func(asked runstatus.FollowedAsked) *runstatus.Followed {
		t.Helper()
		must(t, json.NewEncoder(asks).Encode(asked))
		for {
			var is runstatus.Status
			must(t, json.Unmarshal(ok(lines.ReadBytes('\n'))(t), &is))
			if d := is.Graph.Followed; d != nil && reflect.DeepEqual(d.Asked, asked) {
				return d
			}
		}
	}
}

func TestOnlyDevModeOffersTheOtherDrawings(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	offered := func() (details []runstatus.Detail) {
		for _, v := range cliJSON[runstatus.Status](t, cfg, "status", "--detail", "graph").Graph.Views {
			details = append(details, v.Detail)
		}
		return details
	}
	if is := offered(); !slices.Equal(is, []runstatus.Detail{runstatus.DetailGraph}) {
		t.Errorf("without it, the graph offers %q", is)
	}
	mustCLI(t, cfg, "settings", "set", "app.dev-mode", "true")
	if is := offered(); !slices.Equal(is, []runstatus.Detail{runstatus.DetailGraph, runstatus.DetailLoops, runstatus.DetailEvaluators}) {
		t.Errorf("with it, the graph offers %q", is)
	}
}
