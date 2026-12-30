package mainloop

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type pipes struct {
	waiting  map[Hook]*pipe
	lately   steps
	enough   steps
	earliest time.Time
	now      *pipe
	goes     bool
}

type pipe struct {
	evaluator    Hook
	step         int
	until        time.Time
	waitedEnough bool
	because      []*setOff
}

type setOff struct {
	is   *passing.Change
	left int
}

type steps struct {
	each [][]*pipe
	left int
}

func (s *steps) add(p *pipe) {
	for len(s.each) <= p.step {
		s.each = append(s.each, nil)
	}
	s.each[p.step] = append(s.each[p.step], p)
	s.left++
}

func (s *steps) lowest(isIn func(*pipe) bool) *pipe {
	for at := range s.each {
		for step := s.each[at]; len(step) > 0; step = s.each[at] {
			last := len(step) - 1
			if isIn(step[last]) {
				return step[last]
			}
			step[last] = nil
			s.each[at] = step[:last]
		}
	}
	return nil
}

func (s *steps) takesOut(lowest *pipe) {
	step := s.each[lowest.step]
	last := len(step) - 1
	step[last] = nil
	s.each[lowest.step] = step[:last]
	s.left--
}

func (ps *pipes) none() bool { return len(ps.waiting) == 0 && ps.now == nil }

func (ps *pipes) anyWaitedEnough() bool {
	return ps.enough.left > 0 || ps.now != nil && ps.now.waitedEnough
}

func (ps *pipes) hear(evaluator Hook, until time.Time, waitedEnough bool, because ...*setOff) {
	p := ps.waiting[evaluator]
	if p == nil {
		p = &pipe{evaluator: evaluator, step: evaluator.Step(), until: until}
		if ps.waiting == nil {
			ps.waiting = map[Hook]*pipe{}
		}
		ps.waiting[evaluator] = p
		ps.lately.add(p)
	}
	if waitedEnough {
		ps.hasWaitedEnough(p)
	} else if p.until = earliest(p.until, until); !p.waitedEnough {
		ps.earliest = earliest(ps.earliest, p.until)
	}
	for _, c := range because {
		if !slices.Contains(p.because, c) {
			c.left++
			p.because = append(p.because, c)
		}
	}
}

func (ps *pipes) hasWaitedEnough(p *pipe) {
	if !p.waitedEnough {
		p.waitedEnough = true
		ps.lately.left--
		ps.enough.add(p)
	}
}

func (ps *pipes) age(now time.Time) {
	if ps.earliest.IsZero() || now.Before(ps.earliest) {
		return
	}
	ps.earliest = time.Time{}
	for _, p := range ps.waiting {
		if !now.Before(p.until) {
			ps.hasWaitedEnough(p)
		} else if !p.waitedEnough {
			ps.earliest = earliest(ps.earliest, p.until)
		}
	}
}

func (ps *pipes) lowest(settled bool) *pipe {
	switch {
	case ps.enough.left > 0:
		return ps.enough.lowest(func(*pipe) bool { return true })
	case settled && ps.lately.left > 0:
		return ps.lately.lowest(func(p *pipe) bool { return !p.waitedEnough })
	}
	return nil
}

func (ps *pipes) takes(p *pipe) {
	if p.waitedEnough {
		ps.enough.takesOut(p)
	} else {
		ps.lately.takesOut(p)
	}
	if delete(ps.waiting, p.evaluator); ps.lately.left == 0 {
		ps.earliest = time.Time{}
	}
	ps.now = p
}

func (l *Loop) nextPipe() *pipe {
	if l.builds() && !l.stops() {
		return nil
	}
	return l.pipes.lowest(!l.settles() || l.stops())
}

func (l *Loop) worksOutThePipes() {
	for more := true; more; {
		l.Between(func() { more = l.worksOutTheNext() })
	}
	l.goesOn()
}

func (l *Loop) worksOutTheNext() bool {
	l.mu.Lock()
	l.pipes.age(time.Now())
	p := l.nextPipe()
	if p == nil {
		l.pipes.goes = false
		l.mu.Unlock()
		return false
	}
	l.pipes.takes(p)
	ctx := cmp.Or(l.ctx, context.Background())
	l.mu.Unlock()
	if l.Stands(p.evaluator) {
		_ = p.evaluator.Fire(ctx, Fired{Because: p.changes()})
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pipes.now = nil
	l.isOver(p.because)
	return true
}

func (p *pipe) changes() []*passing.Change {
	are := make([]*passing.Change, 0, len(p.because))
	for _, c := range p.because {
		are = append(are, c.is)
	}
	return are
}

func (l *Loop) GoesOnTo(evaluators []Hook) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.pipes.now
	for _, h := range evaluators {
		l.pipes.hear(h, p.until, p.waitedEnough, p.because...)
	}
}

func (l *Loop) PutsOut(is occurrence.Observed, to []Hook) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.pipes.now
	for _, h := range to {
		l.arrives(&event{to: h, wanted: true, observed: []occurrence.Observed{is}, because: p.changes(), until: p.until})
	}
}

func (l *Loop) isOver(because []*setOff) {
	for _, c := range because {
		if c.left--; c.left == 0 {
			l.over = append(l.over, c.is)
			l.saysChanged(Anytime, []Part{{Name: l.OverIsPart}}, nil, time.Time{}, nil)
		}
	}
}

func (l *Loop) AnyOver() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.over) > 0
}

func (l *Loop) TakesOutWhatsOver() (over []*passing.Change) {
	l.mu.Lock()
	defer l.mu.Unlock()
	over, l.over = l.over, nil
	return over
}
