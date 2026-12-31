package cli

import (
	"context"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

func TestStatusOfOneThingAtEachDetail(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\nschedule: \"0 9 * * *\"\n", "true\n", true)
	enginetest.AddProgram(t, a, "notes", "executable: ./prog\nwrites: false\nschedule: \"0 9 * * *\"\n", "true\n", false)
	mustCLI(t, cfg, "automations", "resume", "backup")
	mustCLI(t, cfg, "automations", "resume", "notes")
	whole := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "all")
	if whole.Head().Status.Health != runstatus.HealthError || whole.ValidUntil == nil || !slices.ContainsFunc(whole.Nodes, func(n runstatus.Node) bool {
		return n.Key == "automation:notes" && n.Status.Health == runstatus.HealthError && len(n.Problems) > 0
	}) || whole.Nodes[0].Key != "core" || !slices.Contains(whole.Nodes[0].Below, "automation:backup") || len(whole.Reaching()) == 0 {
		t.Fatalf("status --detail all: %+v", whole)
	}
	one := cliJSON[runstatus.Status](t, cfg, "status", "backup", "--detail", "all")
	if h := one.Head(); h.Status.Health != runstatus.HealthOK || len(one.Reaching()) != 0 || h.Key != "automation:backup" || !strings.HasPrefix(h.Summary, "Next: ") {
		t.Fatalf("status backup --detail all: %+v", one)
	}
	tree := cliJSON[runstatus.Status](t, cfg, "status", "notes")
	if h := tree.Head(); h.Status.Health != runstatus.HealthError || h.Key != "automation:notes" || !strings.Contains(h.Summary, "notes isn't trusted") ||
		len(tree.Reaching()) != 0 || tree.ValidUntil == nil {
		t.Fatalf("status notes, at tree: %+v", tree)
	}
	if minimum := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "minimum"); len(minimum.Nodes) != 1 || minimum.Nodes[0].Below != nil {
		t.Fatalf("status --detail minimum: %+v", minimum)
	}
	if out := mustCLI(t, cfg, "status"); !strings.Contains(out, "\n  ✗ automation:notes: notes isn't trusted") || strings.Contains(out, "fix: ") {
		t.Fatalf("status: %q", out)
	}
	if out := mustCLI(t, cfg, "status", "notes", "--detail", "all"); !strings.Contains(out, "fix: ") {
		t.Fatalf("status notes --detail all: %q", out)
	}
	cliFails(t, cfg, "nothing called nosuch", "status", "nosuch")
	cliFails(t, cfg, "--detail", "status", "--detail", "most")
}

func onIcon(p runstatus.Point, n *runstatus.Drawn, size float64) bool {
	return math.Abs(math.Hypot(p.X-n.X, p.Y-n.Y)-size/2) < 0.15
}

func TestStatusDrawsTheTreeAsAGraph(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\nschedule: \"0 9 * * *\"\n", "true\n", true)
	enginetest.AddStream(t, a, "cal", "executable: ./watch\nmode: poll\n", "true\n", true)
	enginetest.AddHook(t, a, "meet", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: cal}\n", "true\n", true)
	s := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "graph", "--show", "internal", "--show", "shared")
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
	var words []string
	for _, k := range g.Legend {
		words = append(words, k.Word)
	}
	if strings.Join(words, " ") != "automation internal shared" || stream.Group != "automation" || drawn["stream:app-events"].Drawn.Group != "internal" ||
		drawn["stream:app-events"].Drawn.Icon != "wave" {
		t.Fatalf("the legend's groups are %v, cal's is %q and app-events' %+v", words, stream.Group, drawn["stream:app-events"].Drawn)
	}
	one := cliJSON[runstatus.Status](t, cfg, "status", "stream:cal", "--detail", "graph")
	if len(one.Nodes) != 1 || one.Nodes[0].Drawn.X != one.Graph.IconSize/2 || one.Graph.Width != one.Graph.IconSize {
		t.Fatalf("a graph of one node: %+v", one)
	}
	if all := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "all"); all.Graph != nil || all.Nodes[0].Drawn != nil || all.Nodes[0].Key != "core" {
		t.Fatalf("status --detail all is drawn: %+v", all)
	}
}

func TestOnlyDetailAllSaysHowAThingIsTended(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	for detail, listed := range map[string]bool{"minimum": false, "tree": false, "graph": false, "all": true} {
		s := cliJSON[runstatus.Status](t, cfg, "status", "--detail", detail)
		if got := slices.ContainsFunc(s.Nodes, func(n runstatus.Node) bool { return len(n.TendedBy) > 0 || n.JudgesItself }); got != listed {
			t.Errorf("--detail %s says how things are tended: %t", detail, got)
		}
		for _, n := range s.Nodes {
			if n.Key != "login shell" || !listed {
				continue
			}
			want := []runstatus.Element{
				{Kind: runstatus.Sensor, Name: "read the login shell's PATH", Short: "read the login shell's PATH", WokenBy: runstatus.Waker{Schedule: "@every 1h0m0s"}},
				{Kind: runstatus.Actuator, Name: "use the login shell's PATH", Short: "use the login shell's PATH", WokenBy: runstatus.Waker{Thing: "login shell"}},
			}
			if !reflect.DeepEqual(n.TendedBy, want) || !n.JudgesItself {
				t.Errorf("the login shell is tended by %+v, and judges itself: %t", n.TendedBy, n.JudgesItself)
			}
		}
	}
}

func TestStatusDrawsTheAppsOwnControlLoops(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	enginetest.AddStream(t, a, "cal", "executable: ./watch\nmode: poll\n", "true\n", true)
	enginetest.AddHook(t, a, "meet", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: cal}\n", "true\n", true)
	s := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "loops")
	if s.Graph == nil || s.Graph.Loops == nil || s.ValidUntil != nil {
		t.Fatalf("status --detail loops: %+v", s)
	}
	loops := map[string]runstatus.Loop{}
	for _, l := range s.Graph.Loops.Each {
		for _, key := range l.Things {
			loops[key] = l
		}
		if l.Open {
			t.Errorf("%v: nothing closes its loop", l.Things)
		}
	}
	for _, key := range []string{"stream:the clock", "permissions", "config", "provider:claude-code", "spending", "core", "data folder", "login shell", "MCP endpoint", "installed app"} {
		if len(loops[key].Things) != 1 {
			t.Errorf("%s has no loop of its own: %+v", key, loops[key])
		}
	}
	if group := loops["stream:what's asked for"].Group; group != "shared" {
		t.Errorf("what's asked for, which every automation hears, is drawn among %q", group)
	}
	if _, drawn := loops["stream:cal"]; drawn {
		t.Error("what I installed is drawn before it's asked for")
	}
	for from, want := range map[string][]string{"permissions": {"core", "permission:notifications"}, "stream:the clock": {"history:meet", "history:meet", "ping addresses", "spending", "tool:notify_me"}, "core": {"data folder", "tool:notify_me"}, "data folder": {"config", "core", "provider:claude-code"}} {
		var to []string
		for _, line := range loops[from].Lines {
			if line.To != "" {
				to = append(to, line.To)
			}
		}
		slices.Sort(to)
		if !slices.Equal(to, want) {
			t.Errorf("%s has arrows to %q, want %q", from, to, want)
		}
	}
	s = cliJSON[runstatus.Status](t, cfg, "status", "--detail", "loops", "--show", "automation", "--hide", "internal", "--hide", "shared")
	if each := s.Graph.Loops.Each; len(each) != 2 || !slices.Equal(slices.Concat(each[0].Things, each[1].Things), []string{"automation:meet", "stream:cal"}) {
		t.Errorf("only what I installed: %+v", each)
	}
	cliFails(t, cfg, "--detail graph or loops", "status", "--hide", "internal")
}

func TestTheGraphHidesWhatIsntInstalledUnlessAsked(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	enginetest.AddStream(t, a, "cal", "executable: ./watch\nmode: poll\n", "true\n", true)
	enginetest.AddHook(t, a, "meet", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: cal}\n", "true\n", true)
	s := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "graph")
	legend := map[string]runstatus.LegendGroup{}
	for _, k := range s.Graph.Legend {
		legend[k.Word] = k
	}
	for _, n := range s.Nodes[1:] {
		if n.Drawn != nil && !legend[n.Drawn.Group].Shown {
			t.Fatalf("%s is drawn, though the legend says its group is hidden", n.Key)
		}
	}
	if internal, shared, mine := legend["internal"], legend["shared"], legend["automation"]; internal.Title != "Internal" || internal.Shown || shared.Title != "Shared" || shared.Shown || !mine.Shown {
		t.Fatalf("the legend: %+v", s.Graph.Legend)
	}
	cliFails(t, cfg, "isn't a group", "status", "--detail", "graph", "--hide", "external")
	cliFails(t, cfg, "both hidden and shown", "status", "--detail", "graph", "--hide", "shared", "--show", "shared")
	cliFails(t, cfg, "--detail graph", "status", "--hide", "shared")
}

func TestAStatusThatsFollowedLeavesOutHowThingsAreTendedButForTheLoops(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	enginetest.Daemon(t, a.Layout.Config())
	for detail, said := range map[runstatus.Detail]bool{runstatus.DetailAll: false, runstatus.DetailGraph: false, runstatus.DetailLoops: true} {
		ctx, stop := context.WithCancel(t.Context())
		var first *engine.StatusFacts
		if err := engine.NewClient(a.Layout).WatchStatus(ctx, engine.StatusQuery{Detail: detail}, func(s *engine.StatusFacts) {
			if first == nil {
				first = s
			}
			stop()
		}); err != nil {
			t.Fatal(err)
		}
		if first == nil || len(first.Nodes) < 2 {
			t.Fatalf("followed with --detail %s: %+v", detail, first)
		}
		if got := slices.ContainsFunc(first.Nodes, func(n runstatus.Node) bool { return len(n.TendedBy) > 0 || n.JudgesItself }); got != said {
			t.Errorf("followed with --detail %s, it says how things are tended: %t", detail, got)
		}
	}
}
