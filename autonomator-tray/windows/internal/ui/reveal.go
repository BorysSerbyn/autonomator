package ui

import (
	"context"
	"sync"
	"time"

	"fyne.io/fyne/v2"
)

const Patience = 250 * time.Millisecond

type After func(time.Duration, func())

func Later(d time.Duration, do func()) { time.AfterFunc(d, func() { fyne.Do(do) }) }

type stage int

const (
	stageAway stage = iota
	stageWaiting
	stageReading
	stageWhole
)

type Reveal struct {
	after         After
	draw          func(whole bool)
	visit         int
	stage         stage
	needs, asides int
	standing      bool
	held, then    []func()
}

func NewReveal(after After, draw func(whole bool)) *Reveal { return &Reveal{after: after, draw: draw} }

func (r *Reveal) Visit(load func()) {
	r.Leave()
	r.needs, r.asides = 0, 0
	load()
	r.stage = stageWaiting
	r.later(func() { r.step(true) })
	r.step(false)
}

func (r *Reveal) Leave() {
	r.visit++
	r.stage, r.then = stageAway, nil
	r.release()
}

func (r *Reveal) Then(do func()) {
	r.then = append(r.then, do)
	r.settle()
}

func (r *Reveal) Hold(apply func()) {
	if r.stage == stageWhole && r.standing {
		r.held = append(r.held, apply)
		return
	}
	apply()
}

func (r *Reveal) step(late bool) {
	switch {
	case r.standing || r.stage != stageWaiting && r.stage != stageReading:
	case r.needs == 0 && (r.asides == 0 || late || r.stage == stageReading):
		r.show(stageWhole)
	case late:
		r.show(stageReading)
	}
	r.settle()
}

func (r *Reveal) show(s stage) {
	r.stage = s
	r.draw(s == stageWhole)
	if s == stageReading || r.asides > 0 {
		r.standing = true
		r.later(func() {
			r.release()
			r.step(false)
		})
	}
}

func (r *Reveal) release() {
	held := r.held
	r.standing, r.held = false, nil
	for _, apply := range held {
		apply()
	}
}

func (r *Reveal) settle() {
	if r.stage != stageWhole || r.needs > 0 {
		return
	}
	then := r.then
	r.then = nil
	for _, do := range then {
		do()
	}
}

func (r *Reveal) later(do func()) { r.after(Patience, r.inThisVisit(do)) }

func (r *Reveal) inThisVisit(do func()) func() {
	visit := r.visit
	return func() {
		if visit == r.visit {
			do()
		}
	}
}

func (r *Reveal) need() (met func()) { return r.awaits(&r.needs) }

func (r *Reveal) Expect() (come func()) { return r.awaits(&r.asides) }

func (r *Reveal) awaits(count *int) (here func()) {
	*count++
	return sync.OnceFunc(r.inThisVisit(func() {
		*count--
		r.step(false)
	}))
}

func (r *Reveal) Async(async Async) Async {
	return func(work func() func()) {
		met := r.need()
		async(func() func() {
			apply := work()
			return func() {
				apply()
				met()
			}
		})
	}
}

func (r *Reveal) Aside(async Async) Async {
	return func(work func() func()) {
		come := r.Expect()
		async(func() func() {
			apply := work()
			return func() {
				r.Hold(func() {
					apply()
					come()
				})
			}
		})
	}
}

func (r *Reveal) Follow(follow Follow) Follow {
	return func(ctx context.Context, on func(line []byte), args ...string) func([]byte) {
		met := r.need()
		return follow(ctx, func(line []byte) {
			on(line)
			met()
		}, args...)
	}
}

func (r *Reveal) FollowAside(follow Follow) Follow {
	return func(ctx context.Context, on func(line []byte), args ...string) func([]byte) {
		come := r.Expect()
		return follow(ctx, func(line []byte) {
			r.Hold(func() {
				on(line)
				come()
			})
		}, args...)
	}
}

func patiently(async Async, after After, late func(), work func() func()) {
	var apply func()
	r := NewReveal(after, func(whole bool) {
		if whole {
			apply()
		} else {
			late()
		}
	})
	r.Visit(func() {
		r.Async(async)(func() func() {
			answer := work()
			return func() { apply = answer }
		})
	})
}
