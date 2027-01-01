//go:build unix

package engine

import (
	"io"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestWithTheClockSetBackWhatWaitsAndWhatsCaughtUpOnRunsOnce(t *testing.T) {
	const front = "executable: ./act\nwrites: false\neach-run: stands-alone\nstaleness: 100h\n"
	ahead := hoursAgo(-2)
	for what, c := range map[string]struct {
		trigger string
		comes   func(t *testing.T, c *onTheClock) (keys []string)
	}{
		"a time": {"schedule: \"0 * * * *\"\n", func(_ *testing.T, c *onTheClock) []string {
			c.at(ahead.Add(-occurrence.TickEvery))
			c.at(ahead)
			return []string{occurrence.Key(ahead)}
		}},
		"an event": {"on: {stream: cal, type: meeting.started}\nrate: 100\n", func(t *testing.T, c *onTheClock) []string {
			ev := event("1", "meeting.started", ahead)
			ev.Heard = ahead
			must(t, c.p.disp.Take(t.Context(), waitsInLine(c.a, occurrence.Of("sheet", occurrence.OnEvent, ev))))
			return []string{"cal:1"}
		}},
		"a catch-up": {"schedule: \"0 * * * *\"\n", func(t *testing.T, c *onTheClock) []string {
			missedAt(t, c.a, "sheet", hoursAgo(4), hoursAgo(3))
			must(t, c.a.change(&catchUpRequested{Name: "sheet", At: ahead}))
			return []string{occurrence.Key(hoursAgo(4)), occurrence.Key(hoursAgo(3))}
		}},
	} {
		for _, body := range []string{"true\n", "exit 1\n"} {
			t.Run(what+" that ends in "+strings.TrimSpace(body), func(t *testing.T) {
				a := testApp(t)
				addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
				addOnEvents(t, a, "sheet", "program.yaml", front+c.trigger, "echo ran >> ran\n"+untilExists("go")+body)
				p := listen(t, a)
				clock := &onTheClock{t: t, a: a, p: p, tick: ticksOn(t, p)}
				clock.at(time.Now())
				byHand := occurrence.At("sheet", occurrence.Manual, time.Now())
				if a.graph.automation("sheet").runnable().On != nil {
					byHand = occurrence.Of("sheet", occurrence.Manual, event("0", "meeting.started", time.Now()))
				}
				a.graph.asks(t.Context(), newRunAsk(t.Context(), byHand, false, "", io.Discard))
				waitUntil(t, "a run by hand", func() bool { return has(a.graph.automation("sheet"), runstatus.OutcomeRunning) })
				want := map[string]int{}
				for _, key := range c.comes(t, clock) {
					want[key] = 1
				}
				now := time.Now()
				clock.at(now)
				writeFile(t, filepath.Join(a.Layout.ProgramData("sheet"), "go"), "")
				ran := func(a *App) (times map[string]int) {
					times = map[string]int{}
					for _, e := range ok(ok(a.runsOf("sheet"))(t).From(time.Time{}))(t) {
						if _, wanted := want[e.Occurrence]; wanted && tookTime(e) {
							times[e.Occurrence]++
						}
					}
					return times
				}
				waitUntil(t, "it ran", func() bool { return maps.Equal(ran(a), want) })
				for i := range 4 {
					clock.at(now.Add(time.Duration(i+1) * occurrence.TickEvery))
					p.sequencer.Going.Wait()
				}
				if got := ran(a); !maps.Equal(got, want) {
					t.Fatalf("ran %v, want %v", got, want)
				}
				b := whatACrashLeaves(t, a)
				startDaemon(t, b, "sheet")
				waitUntil(t, "nothing left to run", func() bool {
					return !b.graph.automation("sheet").catchesUp() && !b.graph.runsOrWillRun("sheet")
				})
				if got := ran(b); !maps.Equal(got, want) {
					t.Fatalf("started again, ran %v, want %v", got, want)
				}
			})
		}
	}
}

func TestRunsFromTheFutureCountTowardsTheRate(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "sheet", "program.yaml", recordingHook+"rate: 2\n", "cat >> got.jsonl\n")
	p := listen(t, a)
	for i := range 2 {
		at := hoursAgo(-2).Add(time.Duration(i) * time.Minute)
		e := entryFor(occurrence.Of("sheet", occurrence.OnEvent, event(at.String(), "meeting.started", at)), runstatus.Run{StartedAt: at, FinishedAt: new(at.Add(time.Second)), Outcome: runstatus.OutcomeSuccess})
		e.Counted = true
		must(t, ends(a, e, "sheet"))
	}
	p.prints("cal", []occurrence.Observed{event("1", "meeting.started", time.Now())})
	p.sequencer.Going.Wait()
	if got := gotEvents(a, "sheet"); len(got) != 0 {
		t.Fatalf("over its rate, it ran for %v", got)
	}
}
