package evaluatorlayout

import (
	"cmp"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	working, watchShown, atRest = 150.0, 500.0, 420.0
	slowness                    = 1.25
	shortestWay, longestWay     = 230.0, 900.0
)

type Change struct {
	State []string
	Ran   map[string]Run
	Told  []string
}

type Run struct {
	New    bool
	Health runstatus.Health
}

func (l *Laid) Play(c Change) runstatus.Play {
	done, lit, fills := map[string]float64{}, map[int]float64{}, map[string]*runstatus.Fill{}
	var play runstatus.Play
	end := 0.0
	arrives := func(listener, heard string, at float64, health runstatus.Health) float64 {
		for _, line := range l.along[[2]string{listener, heard}] {
			leaves := at
			if lit[line] == 0 {
				lit[line] = leaves + min(longestWay, max(shortestWay, l.lengths[line]*slowness))
				play.Lights = append(play.Lights, runstatus.Light{Line: line, From: int(leaves), To: int(lit[line]), Health: health})
			}
			at = max(at, lit[line])
		}
		return at
	}
	for _, e := range l.evaluators {
		run, did := c.Ran[e.Key]
		if !did {
			continue
		}
		var arrivals []float64
		for _, p := range e.State {
			if slices.Contains(c.State, p.Key) {
				arrivals = append(arrivals, arrives(e.Key, p.Key, 0, ""))
				for _, line := range l.along[[2]string{e.Key, p.Key}] {
					if from := l.Lines[line].From; !slices.Contains(play.State, from) {
						play.State = append(play.State, from)
					}
				}
			}
		}
		for _, heard := range e.Hears {
			if from, worked := done[heard.Key]; worked && c.Ran[heard.Key].New {
				arrivals = append(arrivals, arrives(e.Key, heard.Key, from, c.Ran[heard.Key].Health))
			}
		}
		first, last := 0.0, 0.0
		if len(arrivals) > 0 {
			first, last = slices.Min(arrivals), slices.Max(arrivals)
		}
		of := l.markOf(e.Key)
		if _, isStatus := l.Statuses[of]; isStatus {
			play.Statuses = append(play.Statuses, runstatus.Arrival{Key: of, At: int(last)})
		} else {
			last += working
			if f := fills[of]; f == nil {
				fills[of] = &runstatus.Fill{Evaluator: of, From: int(first), To: int(last), New: run.New}
			} else {
				f.From, f.To, f.New = min(f.From, int(first)), max(f.To, int(last)), f.New || run.New
			}
		}
		done[e.Key], end = last, max(end, last)
		if !run.New {
			continue
		}
		if e == l.shows {
			shown := arrives(l.appKey, e.Key, last, run.Health)
			play.Statuses = append(play.Statuses, runstatus.Arrival{Key: l.appKey, At: int(shown)})
			end = max(end, shown+watchShown)
		}
		for _, told := range l.ends {
			if told.Hears == e {
				at := arrives(told.Key, e.Key, last, run.Health)
				if end = max(end, at); slices.Contains(c.Told, told.Key) {
					play.Ends = append(play.Ends, runstatus.Arrival{Key: told.Key, At: int(at)})
				}
			}
		}
	}
	for _, f := range fills {
		play.Fills = append(play.Fills, *f)
	}
	slices.SortFunc(play.Fills, func(a, b runstatus.Fill) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.Evaluator, b.Evaluator))
	})
	play.Took = int(end + atRest)
	return play
}
