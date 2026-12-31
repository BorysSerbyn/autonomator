package mainloop

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type pipes struct {
	goes      bool
	now       *event
	goThrough []*passing.Change
	over      []*passing.Change
}

func (l *Loop) worksOutThePipes() {
	for more := true; more; {
		l.Between(func() { more = l.worksOutTheNext() })
	}
	l.goesOn()
}

func (l *Loop) worksOutTheNext() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	h := l.next(Showing)
	if h == nil {
		l.pipes.goes = false
		l.areOver()
		return false
	}
	e := l.takes(h)
	l.pipes.now = e
	l.mu.Unlock()
	err := l.runs(h, e)
	l.mu.Lock()
	l.pipes.now = nil
	l.isDone(h, err)
	return true
}

func (l *Loop) GoesOnTo(evaluators []Hook) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.pipes.now
	for _, h := range evaluators {
		l.arrives(&event{to: h, overdue: now.overdue, because: slices.Clip(now.because)})
	}
}

func (l *Loop) PutsOut(is occurrence.Observed, to []Hook) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.pipes.now
	for _, h := range to {
		l.arrives(&event{to: h, overdue: now.overdue, because: slices.Clip(now.because), observed: []occurrence.Observed{is}})
	}
}

func (l *Loop) areOver() {
	if p := &l.pipes; len(p.goThrough) > 0 && !l.shows() {
		p.over, p.goThrough = append(p.over, p.goThrough...), nil
		l.saysChanged(Anytime, []Part{{Name: l.OverIsPart}}, nil, nil)
	}
}

func (l *Loop) AnyOver() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.pipes.over) > 0
}

func (l *Loop) TakesOutWhatsOver() (over []*passing.Change) {
	l.mu.Lock()
	defer l.mu.Unlock()
	over, l.pipes.over = l.pipes.over, nil
	return over
}
