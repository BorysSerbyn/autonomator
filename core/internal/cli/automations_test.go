package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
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
	many := timesOver(t, some, "standup", 60)
	for i := range 9 {
		stream := many.Automations.Streams[0]
		stream.Name += strconv.Itoa(i)
		many.Automations.Streams = append(many.Automations.Streams, stream)
	}
	for i, each := range many.Automations.Each {
		for j, trigger := range each.RunIt {
			if trigger.Stream == "mailbox" {
				each.RunIt[j].Stream += strconv.Itoa(i % 9)
			}
		}
	}
	hooked := views.Following(runstatus.DetailAutomations, some)(runstatus.FollowedAsked{Graph: "standup", Width: 760, Height: 723}).Graph.Followed
	if !says(hooked, "A letter arrived", "None by 09:00", "A manual ask", "run it", "run what it missed", "show its 5 triggers") {
		t.Errorf("its hooks are drawn as %q", textsOf(hooked))
	}
	for name, facts := range map[string]*engine.StatusFacts{"nothing yet": nothingYet, "some": some, "many": many} {
		t.Run(name, func(t *testing.T) {
			facts.Automations.Jobs = jobsOf(facts.Automations.Each)
			if name != "nothing yet" {
				facts.Automations.EndedLast = &runstatus.Run{Hook: "standup", FinishedAt: new(time.Now()), Outcome: runstatus.OutcomeSuccess}
			}
			drawn := views.Following(runstatus.DetailAutomations, facts)
			for _, room := range [][2]int{{340, 300}, {390, 690}, {560, 500}, {699, 500}, {700, 500}, {741, 671}, {1100, 900}, {2000, 1200}} {
				for _, graph := range []string{"", "standup", "standup7"} {
					ask := func(open ...string) *runstatus.Followed {
						return drawn(runstatus.FollowedAsked{Graph: graph, Open: open, Width: room[0], Height: room[1]}).Graph.Followed
					}
					closed := ask()
					holdsTogether(t, closed)
					withTheLine := ask("the whole line")
					holdsTogether(t, withTheLine)
					coversNothing(t, withTheLine)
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

func coversNothing(t *testing.T, d *runstatus.Followed) {
	t.Helper()
	marks := map[string]runstatus.FollowedMark{}
	for _, m := range d.Marks {
		marks[m.Key] = m
	}
	fold, ended := marks["over"], marks["ended last"]
	if fold.Key != "" && ended.Key != "" && fold.Y+fold.Height/2 > ended.Y {
		t.Errorf("%+v folds its line at %g, over what ended last at %g", d.Asked, fold.Y, ended.Y)
	}
}

func TestThoseFoldedAwayShowTheWorstOfTheirHealths(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	enginetest.Daemon(t, a.Layout.Config())
	many := timesOver(t, factsAt(t, a, runstatus.DetailAutomations), "standup", 60)
	for i := range many.Automations.Each {
		many.Automations.Each[i].Node.Status.Health = runstatus.HealthError
	}
	d := views.Following(runstatus.DetailAutomations, many)(runstatus.FollowedAsked{Width: 741, Height: 671}).Graph.Followed
	i := slices.IndexFunc(d.Marks, func(m runstatus.FollowedMark) bool { return m.Key == "health of folded" })
	if i < 0 || d.Marks[i].Health != runstatus.HealthError {
		t.Errorf("all of them fail, and those folded away are drawn as %+v", d.Marks[max(0, i)])
	}
}

func TestWhatEndedLastIsTheLastRunThatWent(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue", "review": "queue"}, nil)
	morning := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	ran := func(name string, origin string, after, took time.Duration, as runstatus.Outcome) {
		began, ended := morning.Add(after), morning.Add(after+took)
		enginetest.SaveRun(t, a, history.Entry{Run: runstatus.Run{Hook: name, Origin: origin, Occurrence: occurrence.Key(began), For: &began, StartedAt: began, FinishedAt: &ended, Outcome: as}})
	}
	ran("review", occurrence.StoredClock, 0, time.Minute, runstatus.OutcomeSuccess)
	ran("standup", occurrence.CatchUp, time.Hour, time.Minute, runstatus.OutcomeFailed)
	ran("standup", occurrence.StoredClock, 2*time.Hour, 0, runstatus.OutcomeMissed)
	ran("review", occurrence.StoredClock, 2*time.Hour, 0, runstatus.OutcomeStopped)
	enginetest.Daemon(t, a.Layout.Config())
	if last := factsAt(t, a, runstatus.DetailAutomations).Automations.EndedLast; last == nil || last.Hook != "standup" || last.Outcome != runstatus.OutcomeFailed {
		t.Errorf("standup caught up last, and what ended last is %+v", last)
	}
}

func TestWhatCantBeReadOrIsntInstalledIsDrawnToo(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	enginetest.Daemon(t, a.Layout.Config())
	hearing := func(name, stream string) automations.Definition {
		return enginetest.AddHook(t, a, name, "routine.yaml", "executable: ./act\nwrites: false\non: {stream: "+stream+"}\n", "true\n", true)
	}
	enginetest.AddStream(t, a, "mailbox", "executable: ./watch\nmode: live\n", "true\n", true)
	hearing("standup", "mailbox")
	hearing("backup", "pings")
	broken := hearing("review", "pings").Path()
	must(t, os.WriteFile(broken, []byte("executable: [\n"), 0o600))
	must(t, os.RemoveAll(filepath.Join(a.Layout.Streams(), "mailbox")))
	enginetest.FilesChanged(t, a)
	d := views.Following(runstatus.DetailAutomations, factsAt(t, a, runstatus.DetailAutomations))(runstatus.FollowedAsked{Width: 1100, Height: 671}).Graph.Followed
	holdsTogether(t, d)
	if !slices.Contains(textsOf(d), "isn't installed") {
		t.Errorf("the stream that isn't installed doesn't say so: %q", textsOf(d))
	}
	health := map[string]runstatus.Health{}
	for _, m := range d.Marks {
		health[m.Key] = m.Health
	}
	for _, l := range d.Lines {
		health[l.From+" > "+l.To] = l.Health
	}
	for what, is := range map[string]runstatus.Health{"health of review": runstatus.HealthError, "stream mailbox > health of standup": runstatus.HealthError, "stream pings > health of backup": ""} {
		if drawn, known := health[what]; !known || drawn != is {
			t.Errorf("it draws %q as %q, not as %q: %q", what, drawn, is, textsOf(d))
		}
	}
}

func TestServeTellsOfAJobThatsHeld(t *testing.T) {
	goesOn := make(chan struct{})
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, map[string]chan struct{}{"standup": goesOn})
	enginetest.Daemon(t, a.Layout.Config())
	first := enginetest.RunByDaemon(a, "standup")
	enginetest.WaitOutcome(t, a, "standup", runstatus.OutcomeRunning)
	c, tells := startServe(t, a.Layout.Config(), true), make(chan struct{}, 100)
	go func() {
		for m := (remote.Message{}); c.conn.Receive(&m) == nil; m = (remote.Message{}) {
			if m.Type == "evaluated" {
				tells <- struct{}{}
			}
		}
	}()
	for quiet := false; !quiet; {
		select {
		case <-tells:
		case <-time.After(time.Second):
			quiet = true
		}
	}
	second := enginetest.RunByDaemon(a, "standup")
	select {
	case <-tells:
	case <-time.After(5 * time.Second):
		t.Error("a second job is held, and serve told of nothing")
	}
	close(goesOn)
	must(t, <-first)
	must(t, <-second)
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
