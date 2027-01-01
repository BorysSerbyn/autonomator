package sequencer

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
)

func (s *Sequencer) Following(by context.Context) (following context.Context, over func(ctx context.Context) error) {
	if runIn(by) != nil {
		return by, func(context.Context) error { return nil }
	}
	heard, follows := newWaiter(false), newWaiter(true)
	following, allSaid := askedFor(by, heard, follows)
	return following, func(ctx context.Context) error {
		allSaid()
		return cmp.Or(follows.wait(ctx), heard.wait(ctx))
	}
}

func (s *Sequencer) Follows(by context.Context, evs ...Event) (over func(ctx context.Context) error) {
	following, over := s.Following(by)
	s.Takes(following, evs...)
	return over
}

func (s *Sequencer) Heard(by context.Context, again bool, evs ...Event) (done func(ctx context.Context) error) {
	w := newWaiter(false)
	asking, allSaid := askedFor(by, w)
	s.takes(asking, again, evs)
	allSaid()
	return w.wait
}

func (s *Sequencer) OnceDone[H Hook](ctx context.Context, hooks ...H) error {
	s.mu.Lock()
	asked := s.taken
	s.mu.Unlock()
	return s.once(ctx, func() bool {
		return !slices.ContainsFunc(hooks, func(h H) bool {
			now := s.hooks[h.Name()]
			return now.atWork() && !now.stuck || s.stillToOffer(h.Kind(), asked)
		})
	})
}

func (s *Sequencer) stillToOffer(kind Kind, asked int) bool {
	first := s.offering[kind]
	if first == nil && len(s.offered[kind]) > 0 {
		first = s.offered[kind][0]
	}
	return first != nil && first.came <= asked
}

func (s *Sequencer) OnceBuilt(ctx context.Context) error {
	return s.once(ctx, func() bool { return !s.left(Builder) })
}

func (s *Sequencer) StillBuilds() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.left(Builder)
}

func (s *Sequencer) once(ctx context.Context, so func() bool) error {
	for {
		s.mu.Lock()
		if so() {
			s.mu.Unlock()
			return nil
		}
		if s.moved == nil {
			s.moved = make(chan struct{})
		}
		moved := s.moved
		s.mu.Unlock()
		select {
		case <-moved:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (s *Sequencer) saysItMoved() {
	if s.moved != nil {
		close(s.moved)
		s.moved = nil
	}
}

type waiter struct {
	follows bool
	done    chan struct{}
	mu      sync.Mutex
	left    int
	errs    []error
}

func newWaiter(follows bool) *waiter {
	return &waiter{follows: follows, left: 1, done: make(chan struct{})}
}

func (w *waiter) begins() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.left++
}

func (w *waiter) ends(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil && !w.follows {
		w.errs = append(w.errs, err)
	}
	if w.left--; w.left == 0 {
		close(w.done)
	}
}

func (w *waiter) wait(ctx context.Context) error {
	select {
	case <-w.done:
		return errors.Join(w.errs...)
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

type awaited []*waiter

func (a *awaited) byAll(of awaited) {
	for _, w := range of {
		if !slices.Contains(*a, w) {
			w.begins()
			*a = append(*a, w)
		}
	}
}

func (a *awaited) byWhoFollows(of awaited) {
	for _, w := range of {
		if w.follows {
			a.byAll(awaited{w})
		}
	}
}

func (a *awaited) ended(err error) {
	for _, w := range *a {
		w.ends(err)
	}
	*a = nil
}

func whoAwaits(by context.Context) (who awaited) {
	if r := runIn(by); r != nil {
		who.byWhoFollows(r.awaited)
	}
	who.byAll(asks(by))
	return who
}

type asksKey struct{}

func asks(by context.Context) awaited {
	is, _ := by.Value(asksKey{}).(awaited)
	return is
}

func askedFor(by context.Context, each ...*waiter) (asking context.Context, allSaid func()) {
	who := awaited(each)
	return context.WithValue(by, asksKey{}, slices.Concat(asks(by), who)), func() { who.ended(nil) }
}

type goKey struct{}

func in(ctx context.Context, is *run) context.Context { return context.WithValue(ctx, goKey{}, is) }

func OnItsOwn(ctx context.Context) context.Context { return in(ctx, nil) }

func runIn(ctx context.Context) *run {
	is, _ := ctx.Value(goKey{}).(*run)
	return is
}
