package cli

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

func TestWithoutTheDaemonCommandsSaySoAndDoNothingElse(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	if out := mustCLI(t, cfg, "status"); !strings.Contains(out, "✗ the daemon isn't running") || strings.Count(out, "✗") != 1 {
		t.Fatalf("status: %q", out)
	}
	for _, args := range [][]string{{"status", "--check"}, {"doctor"}} {
		cliFails(t, cfg, "1 problem", args...)
		if out, _ := cli(t, cfg, args...); !strings.Contains(out, "✗ the daemon isn't running") || !strings.Contains(out, "fix: autono login-items start") || strings.Count(out, "✗") != 1 {
			t.Fatalf("%s: %q", args, out)
		}
	}
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\n", "true\n", false)
	for _, args := range [][]string{{"run", "backup", "--dry-run"}, {"automations", "delete", "backup"}} {
		cliFails(t, cfg, "the daemon isn't running", args...)
	}
	if _, err := a.Runnable("backup"); err != nil {
		t.Fatalf("deleted without the daemon: %v", err)
	}
}

func TestStatusOfOneThingAtEachDetail(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\nschedule: \"0 9 * * *\"\n", "true\n", true)
	enginetest.AddProgram(t, a, "notes", "executable: ./prog\nwrites: false\nschedule: \"0 9 * * *\"\n", "true\n", false)
	enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "automations", "resume", "backup")
	mustCLI(t, cfg, "automations", "resume", "notes")
	whole := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "all")
	if whole.Health != runstatus.HealthError || whole.ValidUntil != nil || !slices.ContainsFunc(whole.Nodes, func(n runstatus.Node) bool {
		return n.Key == "automation:notes" && n.Health == runstatus.HealthError
	}) || whole.Nodes[0].Key != "core" || !slices.Contains(whole.Nodes[0].Below, "automation:backup") {
		t.Fatalf("status --detail all: %+v", whole)
	}
	one := cliJSON[runstatus.Status](t, cfg, "status", "backup", "--detail", "all")
	if one.Health != runstatus.HealthOK || len(one.Entries) != 1 || one.Entries[0].Name != "backup" || len(one.Reasons) != 0 || one.Nodes[0].Key != "automation:backup" {
		t.Fatalf("status backup --detail all: %+v", one)
	}
	line := cliJSON[runstatus.Status](t, cfg, "status", "notes", "--detail", "line")
	if line.Health != runstatus.HealthError || line.Reasons != nil || line.Nodes != nil || line.ValidUntil == nil {
		t.Fatalf("status notes --detail line: %+v", line)
	}
	if out := mustCLI(t, cfg, "status", "--detail", "line"); !strings.Contains(out, "\n- notes isn't trusted") {
		t.Fatalf("status --detail line: %q", out)
	}
	if out := mustCLI(t, cfg, "status", "notes"); !strings.Contains(out, "fix: ") {
		t.Fatalf("status notes: %q", out)
	}
	cliFails(t, cfg, "nothing called nosuch", "status", "nosuch")
	cliFails(t, cfg, "--detail", "status", "--detail", "most")
}

func onIcon(p runstatus.Point, n *runstatus.Drawn, size float64) bool {
	return math.Abs(math.Hypot(p.X-n.X, p.Y-n.Y)-size/2) < 0.001
}

func TestStatusDrawsTheTreeAsAGraph(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\nschedule: \"0 9 * * *\"\n", "true\n", true)
	enginetest.AddStream(t, a, "cal", "executable: ./watch\nmode: poll\n", "true\n", true)
	enginetest.AddHook(t, a, "meet", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: cal}\n", "true\n", true)
	enginetest.Daemon(t, cfg)
	s := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "graph", "--show", "gatherer", "--show", "reactor")
	g := s.Graph
	if g == nil || s.ValidUntil != nil || len(s.Nodes) < 4 {
		t.Fatalf("status --detail graph: %+v", s)
	}
	drawn := map[string]runstatus.Node{}
	for _, n := range s.Nodes {
		if n.Drawn == nil || len(n.Drawn.Edges) != len(n.Below) {
			t.Fatalf("%s isn't drawn with an edge to each below it: %+v", n.Key, n.Drawn)
		}
		drawn[n.Key] = n
	}
	core, hook, stream := drawn["core"].Drawn, drawn["automation:meet"].Drawn, drawn["stream:cal"].Drawn
	if core.Icon != "home" || hook.Icon != "bolt" || hook.Label != "Hook · meet" || drawn["automation:backup"].Drawn.Icon != "clock" ||
		stream.Icon != "wave" || stream.Label != "Stream · cal" || drawn["automation:backup"].Drawn.Summary == "" {
		t.Fatalf("the nodes' kinds: core %+v, meet %+v, cal %+v", core, hook, stream)
	}
	if core.Opens != nil || stream.Opens == nil || stream.Opens.Action != "show-stream" || stream.Opens.Stream != "cal" {
		t.Fatalf("what clicking opens: the app %+v, cal %+v", core.Opens, stream.Opens)
	}
	for _, n := range drawn {
		for _, e := range n.Drawn.Edges {
			to := drawn[e.To].Drawn
			first, last := e.Points[0], e.Points[len(e.Points)-1]
			if !onIcon(first, n.Drawn, g.IconSize) || !onIcon(last, to, g.IconSize) {
				t.Fatalf("%s's edge to %s runs from %v to %v", n.Key, e.To, first, last)
			}
		}
	}
	icons := map[string]bool{}
	for _, k := range g.Legend {
		if icons[k.Icon] {
			t.Fatalf("the legend has %s twice: %+v", k.Icon, g.Legend)
		}
		icons[k.Icon] = true
	}
	for _, want := range []string{"home", "clock", "bolt", "wave"} {
		if !icons[want] {
			t.Fatalf("the legend lacks %s: %+v", want, g.Legend)
		}
	}
	one := cliJSON[runstatus.Status](t, cfg, "status", "stream:cal", "--detail", "graph")
	if len(one.Nodes) != 1 || one.Nodes[0].Drawn.X != one.Graph.IconSize/2 || one.Graph.Width != one.Graph.IconSize {
		t.Fatalf("a graph of one node: %+v", one)
	}
	if all := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "all"); all.Graph != nil || all.Nodes[0].Drawn != nil || all.Nodes[0].Kind != "core" {
		t.Fatalf("status --detail all is drawn: %+v", all)
	}
}

func TestTheGraphHidesKindsAndHangsWhatTheyLeadToFromWhatLeadsToThem(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.AddStream(t, a, "cal", "executable: ./watch\nmode: poll\n", "true\n", true)
	enginetest.AddHook(t, a, "meet", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: cal}\n", "true\n", true)
	enginetest.Daemon(t, cfg)
	drawn := func(s runstatus.Status) map[string][]string {
		edges := map[string][]string{}
		for _, n := range s.Nodes {
			if n.Drawn != nil {
				edges[n.Key] = []string{}
				for _, e := range n.Drawn.Edges {
					edges[n.Key] = append(edges[n.Key], e.To)
				}
			}
		}
		return edges
	}
	s := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "graph")
	byDefault := drawn(s)
	for key := range byDefault {
		if strings.HasPrefix(key, "gatherer:") || strings.HasPrefix(key, "reactor:") {
			t.Fatalf("%s is drawn by default", key)
		}
	}
	if !slices.Contains(byDefault["core"], "permission:notifications") {
		t.Fatalf("the permission a hidden reactor needs doesn't hang from the app: %v", byDefault["core"])
	}
	legend := map[string]runstatus.LegendKind{}
	for _, k := range s.Graph.Legend {
		legend[k.Title] = k
	}
	if g, head := legend["Gatherer"], legend["Autonomator"]; g.Hide != "gatherer" || g.Shown || head.Hide != "" || !head.Shown || !legend["Hook"].Shown {
		t.Fatalf("the legend: %+v", s.Graph.Legend)
	}
	streamless := drawn(cliJSON[runstatus.Status](t, cfg, "status", "--detail", "graph", "--hide", "stream", "--show", "reactor"))
	if _, ok := streamless["stream:cal"]; ok || len(streamless["automation:meet"]) != 0 || len(streamless["reactor:notify of status changes"]) != 1 {
		t.Fatalf("hiding streams and showing reactors draws %v", streamless)
	}
	cliFails(t, cfg, "isn't a kind", "status", "--detail", "graph", "--hide", "chore")
	cliFails(t, cfg, "--detail graph", "status", "--hide", "stream")
}
