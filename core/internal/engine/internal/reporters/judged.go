package reporters

import "github.com/BorysSerbyn/autonomator/core/internal/runstatus"

type Change struct{ Was, Is *runstatus.Snapshot }

type Judged struct {
	newest *judgement
	told   map[string]*judgement
}

type judgement struct {
	snap *runstatus.Snapshot
	next *judgement
}

func (j *Judged) Add(s *runstatus.Snapshot) {
	is := &judgement{snap: s}
	switch {
	case j.newest == nil:
	case j.newest.snap == s:
		return
	default:
		j.newest.next = is
	}
	j.newest = is
}

func (j *Judged) Untold(reporter string) []Change {
	if j.newest == nil {
		return nil
	}
	var out []Change
	at := j.told[reporter]
	if at == nil {
		at = j.newest
		out = append(out, Change{Is: at.snap})
	}
	for ; at.next != nil; at = at.next {
		out = append(out, Change{at.snap, at.next.snap})
	}
	if j.told == nil {
		j.told = map[string]*judgement{}
	}
	j.told[reporter] = at
	return out
}
