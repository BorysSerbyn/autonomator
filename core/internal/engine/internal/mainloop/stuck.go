package mainloop

import "time"

const sleepCountsFor = time.Second

func (l *Loop) getsStuckAfter(atMost time.Duration, h *hookNow, r *run) {
	if atMost == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.countsDown(atMost, h, r)
}

func (l *Loop) countsDown(left time.Duration, h *hookNow, r *run) {
	step := min(left, sleepCountsFor)
	r.countdown = time.AfterFunc(step, func() {
		if l.runsOut(left-step, h, r) {
			l.goesOn()
			l.StuckOrNot(h.name)
		}
	})
}

func (l *Loop) runsOut(left time.Duration, h *hookNow, r *run) (stuck bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case h.run != r:
		return false
	case left > 0:
		l.countsDown(left, h, r)
		return false
	}
	h.stuck = true
	r.awaited.ended(h.isStuck())
	for _, e := range h.waits {
		e.awaited.ended(h.isStuck())
	}
	l.isLate(r)
	l.saysWhenBuilt()
	return true
}

func (l *Loop) IsStuck(hook string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	h := l.hooks[hook]
	return h != nil && h.stuck
}
