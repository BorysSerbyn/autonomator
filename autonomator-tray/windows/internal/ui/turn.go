package ui

import (
	"context"
	"sync"
	"time"

	"fyne.io/fyne/v2"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const Patience = 250 * time.Millisecond

type After func(time.Duration, func())

func Later(d time.Duration, do func()) { time.AfterFunc(d, func() { fyne.Do(do) }) }

type drawn int

const (
	before drawn = iota
	reading
	whole
)

type Turn struct {
	after         After
	draw          func(whole bool)
	needs, asides int
	began, late   bool
	drawn         drawn
	standing      bool
	held          []func()
}

func NewTurn(after After, draw func(whole bool)) *Turn { return &Turn{after: after, draw: draw} }

func (t *Turn) Begin() {
	t.began = true
	t.step()
	if t.drawn == before {
		t.after(Patience, func() {
			t.late = true
			t.step()
		})
	}
}

func (t *Turn) Abandon() { t.draw = func(bool) {} }

func (t *Turn) step() {
	switch {
	case !t.began || t.standing || t.drawn == whole:
	case t.needs == 0 && (t.asides == 0 || t.late):
		t.drawn = whole
		t.draw(true)
		if t.asides > 0 {
			t.stand()
		}
	case t.late && t.drawn == before:
		t.drawn = reading
		t.draw(false)
		t.stand()
	}
}

func (t *Turn) stand() {
	t.standing = true
	t.after(Patience, func() {
		held := t.held
		t.standing, t.held = false, nil
		for _, apply := range held {
			apply()
		}
		t.step()
	})
}

func (t *Turn) Need() (met func()) {
	t.needs++
	return sync.OnceFunc(func() {
		t.needs--
		t.step()
	})
}

func (t *Turn) Async(async Async) Async {
	return func(work func() func()) {
		met := t.Need()
		async(func() func() {
			apply := work()
			return func() {
				apply()
				met()
			}
		})
	}
}

func (t *Turn) Aside(async Async) Async {
	return func(work func() func()) {
		t.asides++
		async(func() func() {
			apply := work()
			return func() {
				answered := func() {
					apply()
					t.asides--
					t.step()
				}
				if t.drawn == whole && t.standing {
					t.held = append(t.held, answered)
					return
				}
				answered()
			}
		})
	}
}

func (t *Turn) Follow(follow Follow) Follow {
	return func(ctx context.Context, on func(*contract.RunStatus), args ...string) {
		met := t.Need()
		follow(ctx, func(s *contract.RunStatus) {
			on(s)
			met()
		}, args...)
	}
}

func patiently(async Async, late func(), work func() func()) {
	var apply func()
	t := NewTurn(Later, func(whole bool) {
		if whole {
			apply()
		} else {
			late()
		}
	})
	t.Async(async)(func() func() {
		answer := work()
		return func() { apply = answer }
	})
	t.Begin()
}
