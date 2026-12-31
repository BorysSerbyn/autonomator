package cli

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAnAutomationsGraphFollowsItsJobs(t *testing.T) {
	goesOn := map[string]chan struct{}{"standup": make(chan struct{}), "review": make(chan struct{})}
	a := enginetest.Fixture(t, map[string]string{"standup": "queue", "review": "queue"}, goesOn)
	enginetest.Daemon(t, a.Layout.Config())
	ask := asking(t, a, runstatus.DetailAutomations)
	room := runstatus.FollowedAsked{Width: 741, Height: 671}
	shows := func(asked runstatus.FollowedAsked, what string, is func(d *runstatus.Followed) bool) *runstatus.Followed {
		t.Helper()
		var d *runstatus.Followed
		for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
			if d = ask(asked); is(d) {
				holdsTogether(t, d)
				keepsItsContract(t, d)
				return d
			}
		}
		t.Fatalf("it never showed %s: %q", what, textsOf(d))
		return nil
	}
	shows(room, "nothing", func(d *runstatus.Followed) bool { return says(d, "standup", "review", "Nothing runs") })

	first := enginetest.RunByDaemon(a, "standup")
	shows(room, "the run", func(d *runstatus.Followed) bool { return says(d, "Running", "Run now") && !says(d, "Queue") })
	second := enginetest.RunByDaemon(a, "review")
	d := shows(room, "what waits for it", func(d *runstatus.Followed) bool { return says(d, "Running", "Queue", "1") })
	if s := d.Shown; s == nil || s.Name != "review" || len(s.Play.Lights) < 2 || len(s.Play.Reach) == 0 || len(d.Changes.Each) != 1 {
		t.Errorf("review's job just came, and it plays %+v", s)
	}
	again := make(chan error, 1)
	go func() {
		_, err := a.RunByDaemon(context.Background(), engine.RunAsked{Name: "standup", DryRun: true}, io.Discard)
		again <- err
	}()
	one := room
	one.Graph = "standup"
	d = shows(one, "its second job", func(d *runstatus.Followed) bool {
		return says(d, "Dry run", "held", "Stops by", "its prompt", "A manual ask")
	})
	if s := d.Shown; s == nil || len(s.Play.Lights) < 3 {
		t.Errorf("a manual ask goes through its trigger and its hook, and it plays %+v", s)
	}
	for _, h := range d.Marks {
		if h.Key == "job review" && h.Press == nil {
			t.Error("another's job doesn't lead to its graph")
		}
	}

	close(goesOn["standup"])
	must(t, <-first)
	shows(room, "how it ended", func(d *runstatus.Followed) bool { return says(d, "Ended last", "standup", "Running") })
	close(goesOn["review"])
	must(t, <-second)
	must(t, <-again)
	shows(room, "nothing once they're done", func(d *runstatus.Followed) bool { return says(d, "Nothing runs", "Ended last") })
}

func TestTheAutomationsAreDrawnForTheirRoom(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	nothingYet := factsAt(t, a, runstatus.DetailAutomations)
	enginetest.AddStream(t, a, "mailbox", "executable: ./watch\nmode: poll\nevents: {mail.arrived: a letter arrived}\n", "true\n", true)
	enginetest.AddHook(t, a, "standup", "routine.yaml", "executable: ./act\nwrites: false\neach-run: stands-alone\non: {stream: mailbox, type: mail.arrived}\nexpect: {schedule: 0 9 * * *, grace: 1h}\n", "true\n", true)
	some := factsAt(t, a, runstatus.DetailAutomations)
	many := timesOver(t, timesOver(t, some, "standup", 60), "mailbox", 9)
	hooked := views.Following(some)(runstatus.FollowedAsked{Graph: "standup", Width: 760, Height: 723}).Graph.Followed
	if !says(hooked, "A letter arrived", "None by 09:00", "A manual ask", "run it", "run what it missed", "show its 5 triggers") {
		t.Errorf("its hooks are drawn as %q", textsOf(hooked))
	}
	for name, facts := range map[string]*engine.StatusFacts{"nothing yet": nothingYet, "some": some, "many": many} {
		t.Run(name, func(t *testing.T) {
			facts.Automations.Jobs = jobsOf(facts.Automations.Each)
			drawn := views.Following(facts)
			for _, room := range [][2]int{{340, 300}, {390, 690}, {559, 500}, {560, 500}, {741, 671}, {1100, 900}, {2000, 1200}} {
				for _, graph := range []string{"", "standup", "standup7"} {
					ask := func(open ...string) *runstatus.Followed {
						return drawn(runstatus.FollowedAsked{Graph: graph, Open: open, Width: room[0], Height: room[1]}).Graph.Followed
					}
					closed := ask()
					holdsTogether(t, closed)
					folds, _ := opensIn(closed)
					for _, fold := range folds {
						holdsTogether(t, ask(fold))
					}
					opened := ask(folds...)
					holdsTogether(t, opened)
					keepsItsContract(t, opened)
				}
			}
		})
	}
}

func jobsOf(each []engine.AutomationAtWork) (jobs []engine.JobFacts) {
	now := time.Now()
	for i, one := range each {
		j := engine.JobFacts{Of: one.Name, Taken: now.Add(time.Duration(i)), Came: now, For: now, SetOffBy: engine.SetOffByAnEvent, Events: []string{"mail.arrived"}, Stands: engine.Queued, Place: i}
		if i == 0 {
			j.Stands, j.Runs = engine.Running, &engine.RunsFacts{Since: now, StopsBy: now, Folder: "/data/one", Uses: []string{"calendar"}}
		}
		held := j
		held.Taken, held.Stands, held.SetOffBy = j.Taken.Add(time.Hour), engine.Held, engine.SetOffByAGap
		jobs = append(jobs, j, held)
	}
	return jobs
}

func textsOf(d *runstatus.Followed) (texts []string) {
	for _, t := range d.Texts {
		texts = append(texts, t.Text)
	}
	return texts
}

func says(d *runstatus.Followed, each ...string) bool {
	all := " " + strings.Join(textsOf(d), " ") + " "
	return !slices.ContainsFunc(each, func(one string) bool { return !strings.Contains(all, " "+one+" ") })
}
