package state

import (
	"slices"
	"strconv"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/sequencer"
)

type Write struct{ in *writing }

type writing struct {
	to      *State
	by      string
	over    atomic.Bool
	refused error
	undoes  []func()
	moved   []string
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
	switch {
	case w.in.refused != nil:
	case w.in.to != of.state:
		w.in.refused = NotItsOwn{value, "another app"}
	case w.in.by != "" && w.in.by != of.thing:
		w.in.refused = NotItsOwn{value, w.in.by}
	}
	return w.in.refused == nil
}

func (w *writing) moves(stream string) {
	w.moved = append(w.moved, stream)
	w.to.Moved(stream)
}

func (w *writing) undo() {
	for _, undoes := range slices.Backward(w.undoes) {
		undoes()
	}
	w.to.news = nil
	w.to.movedBack(w.moved)
}
