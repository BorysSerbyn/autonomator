package state

import (
	"strconv"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/sequencer"
)

type Write struct{ in *writing }

type writing struct {
	to      *State
	by      string
	over    atomic.Bool
	refused []error
}

type NotItsOwn struct{ What, By string }

func (e NotItsOwn) Error() string {
	return e.What + " can't be changed by " + e.By + ": a hook changes its own thing only"
}

func (w Write) By(thing string, write func() error) error {
	if w.in.by == "" {
		w.in.by = thing
		defer func() { w.in.by = "" }()
	}
	return write()
}

func (w Write) Tells(evs ...sequencer.Event) {
	if w.in == nil || w.in.over.Load() {
		panic("a stream is told something outside of a write")
	}
	to := w.in.to
	for i := range evs {
		if evs[i].ID == "" {
			to.told++
			evs[i].ID = strconv.Itoa(to.told)
		}
	}
	to.news = append(to.news, evs)
}

func (w Write) mayChange(value string, of *owner) bool {
	if w.in == nil || w.in.over.Load() {
		panic(value + " is written outside of a write")
	}
	if w.in.to != of.state {
		return w.in.refuses(value, "another app")
	}
	return w.in.isOf(of.thing, value)
}

func (w *writing) isOf(thing, what string) bool {
	return w.by == "" || w.by == thing || w.refuses(what, w.by)
}

func (w *writing) refuses(what, by string) bool {
	w.refused = append(w.refused, NotItsOwn{what, by})
	return false
}
