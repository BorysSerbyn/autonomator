package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (n *automation) history() *runHistory {
	if is := known(n.g, &runHistory{name: n.name}); is != nil {
		return is
	}
	none := &runHistory{name: n.name, tending: tending{g: n.g}}
	runs := archive.Nowhere[history.Entry](errNotInstalled(n.name))
	none.filed.Starts(runs, runs)
	return none
}

const theJobs = looper.TheJobs

type itsJob = looper.ListedJob[itsRun]

func (n *automation) jobs() []itsJob { return n.g.queue.JobsOf(n.Key()) }

func (n *automation) jobNamed(name string) (is itsJob, there bool) {
	jobs := n.jobs()
	at := slices.IndexFunc(jobs, func(j itsJob) bool { return j.Name == name || j.Is.line != nil && j.Is.line.ID == name })
	if at < 0 {
		return is, false
	}
	return jobs[at], true
}

func (n *automation) hasAJob() bool {
	return slices.ContainsFunc(n.jobs(), func(j itsJob) bool { return !j.Is.ended })
}

func (n *automation) hasAJobNamed(name string) bool {
	_, there := n.jobNamed(name)
	return there
}

func runIn(j itsJob) *automationRun {
	r, _ := j.Work.(*automationRun)
	return r
}

func (n *automation) itsJobs() (lines pointers[*history.Entry]) {
	for _, j := range n.jobs() {
		if j.Is.line != nil {
			lines = append(lines, j.Is.line)
		}
	}
	return lines
}

func (n *automation) jobsRead() evaluating.Input[pointers[*history.Entry]] {
	return evaluating.State(looper.PartOf(n.Key(), theJobs), n.itsJobs)
}

func (n *automation) hasNow(is func(e *history.Entry) bool) bool {
	return slices.ContainsFunc(n.itsJobs(), is)
}

func (g *graph) runsNow() (now []history.Entry) {
	for n := range all[*automation](g) {
		for _, e := range n.itsJobs() {
			now = append(now, *e)
		}
	}
	return now
}

type runsRead struct {
	last, ended, settled *runstatus.Run
	priced               history.Entry
	gaps                 history.Gaps
}

func (n *runHistory) read() runsRead {
	priced, _ := n.runs().Newest(func(e history.Entry) bool { return e.Result != nil })
	return runsRead{n.newest(isALastRun), n.newest(func(e history.Entry) bool { return isALastRun(e) && e.Ended() }), n.newest(settlesHowItGoes), priced, history.Gaps{}}
}

func (n *runHistory) runsRead() evaluating.Input[runsRead] {
	return evaluating.Of3(evaluating.State(looper.PartOf(n.Key(), theRuns), n.read), &n.toFile, &n.gaps, func(is runsRead, toFile *pointers[*history.Entry], gaps *history.Gaps) runsRead {
		for _, e := range toFile.each() {
			is = is.and(e)
		}
		if gaps != nil {
			is.gaps = *gaps
		}
		return is
	})
}

func (n *automation) runsRead() evaluating.Input[runsRead] {
	return evaluating.Of2(n.jobsRead(), alongLines(n.ItsLines(), (*runHistory).runsRead), latestOf)
}

func latestOf(now pointers[*history.Entry], recorded []runsRead) (is runsRead) {
	for _, r := range recorded {
		is = r
	}
	first := slices.IndexFunc(now, func(r *history.Entry) bool { return isALastRun(*r) })
	for _, r := range now {
		is = is.and(r)
	}
	if first >= 0 {
		is.last = &now[first].Run
	}
	return is
}

func (is runsRead) and(r *history.Entry) runsRead {
	if isALastRun(*r) {
		is.last = later(is.last, &r.Run)
		if r.Ended() {
			is.ended = later(is.ended, &r.Run)
		}
	}
	if settlesHowItGoes(*r) {
		is.settled = later(is.settled, &r.Run)
	}
	if r.Result != nil && !r.StartedAt.Before(is.priced.StartedAt) {
		is.priced = *r
	}
	return is
}

func later(than, run *runstatus.Run) *runstatus.Run {
	if than == nil || run.ID == than.ID || !run.StartedAt.Before(than.StartedAt) {
		return run
	}
	return than
}

func (n *automation) lastRun() *runstatus.Run {
	return latestOf(n.itsJobs(), []runsRead{evaluating.Now(n.history().runsRead())}).last
}

func (n *automation) canReadItsRunsSince(at time.Time) error {
	return n.ranSince(at, func(*history.Entry) {})
}

func (n *automation) ranSince(at time.Time, each func(*history.Entry)) error {
	return n.history().runs().Since(at, each)
}
