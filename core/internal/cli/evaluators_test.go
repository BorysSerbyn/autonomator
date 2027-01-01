package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestTheEvaluatorsAreDrawnWholeAndForARoom(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	d := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "evaluators", "--graph", "setup", "--width", "760", "--height", "700").Graph.Followed
	if d == nil || d.Asked.Graph != "setup" || d.Page.Drawing.Width != 760 {
		t.Fatalf("setup's graph is drawn as %+v", d)
	}
	cliFails(t, cfg, "for the room there is", "status", "--detail", "evaluators")
	cliFails(t, cfg, "goes with no name", "status", "stream:the clock", "--detail", "evaluators")
	cliFails(t, cfg, "go with --detail evaluators", "status", "--detail", "graph", "--graph", "setup")
	cliFails(t, cfg, "what to draw from stdin", "status", "--detail", "evaluators", "--watch", "--questions", "--graph", "setup")
}

func TestEveryGraphOfWhatsFollowedIsDrawnForItsRoom(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	nothingYet := theFacts(t, a)
	enginetest.AddStream(t, a, "mailbox", "executable: ./watch\nmode: poll\n", "true\n", true)
	enginetest.AddHook(t, a, "standup", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: mailbox}\n", "true\n", true)
	some := theFacts(t, a)
	many := timesOver(t, timesOver(t, some, "standup", 60), "mailbox", 90)
	for name, facts := range map[string]*engine.StatusFacts{"nothing yet": nothingYet, "some": some, "many": many} {
		t.Run(name, func(t *testing.T) {
			drawn := views.Following(runstatus.DetailEvaluators, facts)
			for _, room := range [][2]int{{340, 300}, {340, 690}, {390, 690}, {440, 900}, {733, 699}, {760, 723}, {1100, 900}, {1440, 930}} {
				ask := func(asked runstatus.FollowedAsked) *runstatus.Followed {
					asked.Width, asked.Height = room[0], room[1]
					return drawn(asked).Graph.Followed
				}
				everything := ask(runstatus.FollowedAsked{})
				keepsItsContract(t, everything)
				if len(everything.Graphs) != 9 {
					t.Fatalf("the legend holds %d graphs", len(everything.Graphs))
				}
				for _, g := range everything.Graphs {
					closed := ask(g.Press)
					holdsTogether(t, closed)
					folds, rows := opensIn(closed)
					opened := [][]string{folds, slices.Concat(folds, rows)}
					for _, one := range slices.Concat(folds, rows) {
						opened = append(opened, []string{one})
					}
					for _, open := range opened {
						holdsTogether(t, ask(runstatus.FollowedAsked{Graph: g.Word, Open: open}))
					}
				}
			}
		})
	}
}

func TestWhatAnEvaluatorHearsIsDrawnWhateverItIs(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	enginetest.Daemon(t, a.Layout.Config())
	facts := theFacts(t, a)
	const unheardOf = "core: what nobody expected"
	for _, end := range facts.Evaluators.Ends {
		at := slices.IndexFunc(facts.Evaluators.Each, func(e engine.EvaluatorFacts) bool { return e.Name == end.Shows })
		facts.Evaluators.Each[at].State = append(facts.Evaluators.Each[at].State, unheardOf)
	}
	drawn := views.Following(runstatus.DetailEvaluators, facts)
	for _, end := range facts.Evaluators.Ends {
		d := drawn(runstatus.FollowedAsked{Graph: end.Word, Width: 760, Height: 723}).Graph.Followed
		if !slices.ContainsFunc(d.Marks, func(m runstatus.FollowedMark) bool {
			return strings.Contains(strings.ToLower(m.Label+strings.Join(m.Says, " ")), "what nobody expected")
		}) {
			t.Errorf("%s hears something new, and its graph shows nothing of it", end.Word)
		}
	}
}

func theFacts(t *testing.T, a *engine.CommandsOwn) *engine.StatusFacts {
	t.Helper()
	return factsAt(t, a, runstatus.DetailEvaluators)
}

func timesOver(t *testing.T, facts *engine.StatusFacts, thing string, n int) (many *engine.StatusFacts) {
	t.Helper()
	var each func(is any) any
	each = func(is any) any {
		switch is := is.(type) {
		case map[string]any:
			for k, v := range is {
				is[k] = each(v)
			}
		case []any:
			var all []any
			for _, one := range is {
				named, isObject := one.(map[string]any)
				if isObject && !strings.Contains(fmt.Sprint(named["key"], named["name"]), thing) || !strings.Contains(fmt.Sprint(one), thing) {
					all = append(all, each(one))
					continue
				}
				for i := range n {
					var another any
					must(t, json.Unmarshal(bytes.ReplaceAll(ok(json.Marshal(one))(t), []byte(thing), fmt.Append(nil, thing, i)), &another))
					all = append(all, another)
				}
			}
			return all
		}
		return is
	}
	var is any
	must(t, json.Unmarshal(ok(json.Marshal(facts))(t), &is))
	must(t, json.Unmarshal(ok(json.Marshal(each(is)))(t), &many))
	return many
}

func opensIn(d *runstatus.Followed) (folds, rows []string) {
	var presses []*runstatus.FollowedAsked
	for _, r := range d.Rows {
		presses = append(presses, r.Press)
	}
	for _, m := range d.Marks {
		presses = append(presses, m.Press)
	}
	for _, p := range presses {
		if p == nil || p.Graph != d.Asked.Graph {
			continue
		}
		for _, what := range p.Open {
			if strings.HasPrefix(what, d.Asked.Graph+" ") {
				rows = []string{what}
			} else if !slices.Contains(folds, what) {
				folds = append(folds, what)
			}
		}
	}
	return folds, rows
}

var drawingContract = sync.OnceValues(func() (*jsonschema.Resolved, error) {
	b, err := os.ReadFile(filepath.Join(contractsDir, "run-status.schema.json"))
	if err != nil {
		return nil, err
	}
	var status jsonschema.Schema
	if err := json.Unmarshal(b, &status); err != nil {
		return nil, err
	}
	return (&jsonschema.Schema{Ref: "#/$defs/RunStatusFollowed", Defs: status.Defs}).Resolve(nil)
})

func keepsItsContract(t *testing.T, d *runstatus.Followed) {
	t.Helper()
	validates(t, ok(drawingContract())(t), "a drawing", d)
}

func holdsTogether(t *testing.T, d *runstatus.Followed) {
	t.Helper()
	joined := map[string]bool{}
	for _, l := range d.Lines {
		joined[l.From], joined[l.To] = true, true
		if len(l.Points) < 2 {
			t.Errorf("%+v draws a line from %q to %q along %d points", d.Asked, l.From, l.To, len(l.Points))
		}
	}
	named := map[string]bool{}
	for _, m := range d.Marks {
		if named[m.Key] || m.Key == "" {
			t.Errorf("%+v draws %q twice", d.Asked, m.Key)
		}
		if named[m.Key] = true; m.X-m.Width/2 < -1 || m.X+m.Width/2 > d.Page.Drawing.Width+1 || m.Y-m.Height/2 < -1 || m.Y+m.Height/2 > d.Height+1 {
			t.Errorf("%+v draws %q outside, at %g, %g, %g by %g", d.Asked, m.Key, m.X, m.Y, m.Width, m.Height)
		}
		if slices.Contains([]string{"state", "told", "evaluator", "status"}, m.Kind) && m.Of == "" && !joined[m.Key] {
			t.Errorf("%+v draws %q with no line", d.Asked, m.Key)
		}
		if part := m.Key[strings.LastIndex(m.Key, ": ")+1:]; m.Kind == "state" && strings.EqualFold(" "+m.Label, part) && !strings.Contains(m.Label, " ") {
			t.Errorf("%q has no plain name", m.Key)
		}
	}
	for _, text := range d.Texts {
		if text.X < 0 || text.X > d.Page.Drawing.Width || text.Y < text.Size/2 || text.Y > d.Height-text.Size/2 {
			t.Errorf("%+v writes %q outside, at %g, %g", d.Asked, text.Text, text.X, text.Y)
		}
	}
	for key := range joined {
		if !named[key] {
			t.Errorf("%+v draws a line of %q, which isn't there", d.Asked, key)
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
		if !named[f.Mark] {
			t.Errorf("%+v fills %q, which isn't there", d.Asked, f.Mark)
		}
	}
}

func TestAChangeIsFollowedToWhatItReaches(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	ask := asking(t, a, runstatus.DetailEvaluators)
	room := runstatus.FollowedAsked{Width: 759, Height: 723}
	ask(room)
	mustCLI(t, cfg, "routines", "pause", "standup")
	var paused runstatus.FollowedChange
	for size := 760; paused.Key == ""; size++ {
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

func TestANotificationIsFollowedToTheStatusThatSentIt(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	enginetest.AddHook(t, a, "standup", "routine.yaml", "executable: ./act\nwrites: false\nschedule: 0 3 * * *\n", "exit 1\n", true)
	cliFails(t, cfg, "exited with status 1", "run", "standup")
	ask, width := asking(t, a, runstatus.DetailEvaluators), 760
	in := func(asked runstatus.FollowedAsked) *runstatus.Followed {
		width++
		asked.Width, asked.Height = width, 723
		return ask(asked)
	}
	pressed := func(d *runstatus.Followed, key string) *runstatus.Followed {
		t.Helper()
		at := slices.IndexFunc(d.Marks, func(m runstatus.FollowedMark) bool { return m.Key == key && m.Press != nil })
		if at < 0 {
			t.Fatalf("%+v has no %q to press", d.Asked, key)
		}
		return in(*d.Marks[at].Press)
	}
	sent := in(runstatus.FollowedAsked{Graph: engine.EndNotifications})
	for sent.Shown == nil || sent.Shown.Name != "notifications" {
		sent = in(runstatus.FollowedAsked{Graph: engine.EndNotifications})
	}
	if !slices.ContainsFunc(sent.Shown.Play.Lights, func(l runstatus.FollowedLight) bool {
		return sent.Lines[l.Line].Dashed && l.From == 0 && l.To == sent.Shown.Play.Begins
	}) {
		t.Errorf("nothing comes from the status before the notification: %+v", sent.Shown.Play)
	}
	red := pressed(sent, "the app's circle")
	if red.Shown == nil || red.Shown.Name != "standup" || red.Shown.Key == sent.Shown.Key {
		t.Fatalf("what sent %+v is shown as %+v", sent.Shown, red.Shown)
	}
	if back := pressed(red, "told: "+engine.NotifiesOfTheStatus); back.Shown.Key != sent.Shown.Key {
		t.Errorf("what %+v sent is shown as %+v", red.Shown, back.Shown)
	}
}

func asking(t *testing.T, a *engine.CommandsOwn, detail runstatus.Detail) func(runstatus.FollowedAsked) *runstatus.Followed {
	t.Helper()
	questions, asks := io.Pipe()
	answers, w := io.Pipe()
	ended := make(chan error, 1)
	go func() {
		ended <- answerQuestions(context.Background(), a.Client, engine.StatusQuery{Detail: detail}, questions, w)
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
	if is := offered(); !slices.Equal(is, []runstatus.Detail{runstatus.DetailGraph, runstatus.DetailMainLoop, runstatus.DetailAutomations}) {
		t.Errorf("without it, the graph offers %q", is)
	}
	mustCLI(t, cfg, "settings", "set", "app.dev-mode", "true")
	if is := offered(); !slices.Equal(is, []runstatus.Detail{runstatus.DetailGraph, runstatus.DetailMainLoop, runstatus.DetailAutomations, runstatus.DetailEvaluators, runstatus.DetailLoops}) {
		t.Errorf("with it, the graph offers %q", is)
	}
}

func factsAt(t *testing.T, a *engine.CommandsOwn, detail runstatus.Detail) *engine.StatusFacts {
	t.Helper()
	return ok(a.Status(t.Context(), engine.StatusQuery{Detail: detail}))(t)
}
