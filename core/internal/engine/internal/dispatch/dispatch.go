package dispatch

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const MaxPending = 50

const NeverStale time.Duration = math.MaxInt64

type Due struct {
	Occurrence occurrence.Actual
	Staleness  time.Duration
	Parallel   bool
	Batch      bool
	Keeps      int
	OnlyIdle   bool
	Turn       Turn
	QueuedAt   *time.Time
	Run        any
	submitted  time.Time
	awaited    []chan error
	again      *time.Duration
}

func (d Due) Hook() string { return d.Occurrence.Hook() }

func (d Due) Again(after time.Duration) {
	if d.again != nil {
		*d.again = after
	}
}

func (d *Due) hold(occ occurrence.Actual) {
	if d.Keeps > 0 {
		occ = occ.Newest(d.Keeps)
	}
	d.Occurrence = occ
}

func (d *Due) absorb(o *Due) {
	d.hold(d.Occurrence.With(o.Occurrence))
	d.awaited = append(d.awaited, o.awaited...)
}

func (d *Due) ended(err error) {
	for _, c := range d.awaited {
		c <- err
	}
}

var ErrDropped = errors.New("dropped before it ran")

func (d Due) staleAt() time.Time {
	at := d.Occurrence.Earliest()
	if !d.submitted.IsZero() && d.submitted.Before(at) {
		at = d.submitted
	}
	return at.Add(d.Staleness)
}

func first(a, b *Due) bool {
	if sa, sb := a.staleAt(), b.staleAt(); !sa.Equal(sb) {
		return sa.Before(sb)
	}
	return a.Hook() < b.Hook()
}

type Dispatcher struct {
	Ctx    context.Context
	Run    func(ctx context.Context, d Due) error
	Full   func(d Due)
	Queued func(d Due)
	Freed  func(hook string)
	Now    func() time.Time
	Hangs  func(hook string, does bool)

	WaitsAtMost, HangsAfter time.Duration

	mu      sync.Mutex
	targets map[string]*target
	queue   []*Due
	working bool
	closing bool
	going   [turns]int
	held    []*Due
	limit   *time.Timer
	round   int
	runs    sync.WaitGroup
}

type target struct {
	busy    bool
	running *Due
	turn    Turn
	late    bool
	halt    context.CancelCauseFunc
	idle    chan struct{}
	queued  *Due
	pending []*Due
	later   chan struct{}
}

func (t *target) noLater() {
	if t.later != nil {
		close(t.later)
		t.later = nil
	}
}

func (d *Dispatcher) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d *Dispatcher) target(name string) *target {
	if d.targets == nil {
		d.targets = map[string]*target{}
	}
	t := d.targets[name]
	if t == nil {
		t = &target{}
		d.targets[name] = t
	}
	return t
}

func (d *Dispatcher) Submit(ctx context.Context, due Due) { d.SubmitAll(ctx, []Due{due}) }

func (d *Dispatcher) SubmitAll(ctx context.Context, dues []Due) {
	if d.Ctx != nil {
		ctx = d.Ctx
	}
	var missed, queued []*Due
	order := make([]*Due, len(dues))
	now := d.now()
	for i := range dues {
		dues[i].hold(dues[i].Occurrence)
		dues[i].submitted, dues[i].again = now, new(time.Duration)
		order[i] = &dues[i]
	}
	sort.SliceStable(order, func(a, b int) bool {
		if order[a].Turn != order[b].Turn {
			return order[a].Turn < order[b].Turn
		}
		return first(order[a], order[b])
	})
	d.mu.Lock()
	for _, due := range order {
		t := d.target(due.Hook())
		if due.OnlyIdle && t.busy || d.closed() {
			due.ended(ErrDropped)
			continue
		}
		if has := t.has(due); has != nil {
			has.awaited = append(has.awaited, due.awaited...)
			continue
		}
		if d.hasToWait(due.Turn) {
			t.noLater()
			d.hold(ctx, due)
			continue
		}
		waits, full := d.place(ctx, due)
		queued = append(queued, waits...)
		if full {
			missed = append(missed, due)
		}
	}
	d.mu.Unlock()
	for _, m := range missed {
		d.Full(*m)
		m.ended(errFull)
	}
	d.announce(queued)
}

func (d *Dispatcher) place(ctx context.Context, due *Due) (queued []*Due, full bool) {
	t := d.target(due.Hook())
	t.noLater()
	switch {
	case due.Batch && t.queued != nil:
		t.queued.absorb(due)
	case due.Batch && len(t.pending) > 0:
		t.pending[len(t.pending)-1].absorb(due)
	case due.Occurrence.IsATime() && t.waitsForATime() != nil:
		t.waitsForATime().absorb(due)
	case t.busy && len(t.pending) >= MaxPending:
		return nil, true
	case t.busy:
		t.pending = append(t.pending, due)
	default:
		return d.start(ctx, t, due, false), false
	}
	return nil, false
}

func (t *target) has(due *Due) *Due {
	if due.Turn != Anytime || due.Occurrence.Origin() != occurrence.OnEvent {
		return nil
	}
	for _, is := range slices.Concat([]*Due{t.running, t.queued}, t.pending) {
		if is != nil && is.Occurrence.Covers(due.Occurrence) {
			return is
		}
	}
	return nil
}

func (t *target) waitsForATime() *Due {
	if i := slices.IndexFunc(t.pending, func(p *Due) bool { return p.Occurrence.IsATime() }); i >= 0 {
		return t.pending[i]
	}
	return nil
}

var errFull = errors.New("too many wait already")

func (d *Dispatcher) Awaiting(ctx context.Context, dues []Due) (ended func(ctx context.Context) error) {
	results := make(chan error, len(dues))
	for i := range dues {
		dues[i].awaited = []chan error{results}
	}
	d.SubmitAll(ctx, dues)
	return func(ctx context.Context) error {
		var errs []error
		for range dues {
			select {
			case err := <-results:
				errs = append(errs, err)
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return errors.Join(errs...)
	}
}

func (d *Dispatcher) start(ctx context.Context, t *target, due *Due, ownTurn bool) []*Due {
	t.began(d, due)
	if due.Parallel {
		d.runs.Add(1)
		go func() {
			defer d.runs.Done()
			d.finished(ctx, due, d.watchedForHanging(due, func() error { return d.runOne(ctx, due) }), false)
		}()
		return nil
	}
	var waiting []*Due
	if d.working && !ownTurn || len(d.queue) > 0 {
		at := d.now()
		due.QueuedAt = &at
		waiting = append(waiting, due)
	}
	t.queued = due
	d.queue = append(d.queue, due)
	if !d.working {
		d.working = true
		d.runs.Add(1)
		go d.work(ctx)
	}
	return waiting
}

func (d *Dispatcher) announce(waiting []*Due) {
	if d.Queued == nil {
		return
	}
	for _, w := range waiting {
		d.Queued(*w)
	}
}

func (d *Dispatcher) runOne(ctx context.Context, due *Due) error {
	ctx, halt := context.WithCancelCause(ctx)
	defer halt(nil)
	d.mu.Lock()
	d.target(due.Hook()).halt = halt
	d.mu.Unlock()
	return d.Run(ctx, *due)
}

func (d *Dispatcher) work(ctx context.Context) {
	defer d.runs.Done()
	for {
		d.mu.Lock()
		if len(d.queue) == 0 {
			d.working = false
			d.mu.Unlock()
			return
		}
		sort.SliceStable(d.queue, func(a, b int) bool { return first(d.queue[a], d.queue[b]) })
		due := d.queue[0]
		d.queue = d.queue[1:]
		d.target(due.Hook()).queued = nil
		d.mu.Unlock()
		d.finished(ctx, due, d.runOne(ctx, due), true)
	}
}

func (d *Dispatcher) finished(ctx context.Context, due *Due, err error, byWorker bool) {
	d.mu.Lock()
	t := d.target(due.Hook())
	t.ended(d)
	due.ended(err)
	t.halt = nil
	if t.idle != nil {
		close(t.idle)
		t.idle = nil
	}
	var queued []*Due
	switch {
	case len(t.pending) > 0:
		next := t.pending[0]
		t.pending = t.pending[1:]
		queued = d.start(ctx, t, next, byWorker)
	case due.again != nil && *due.again > 0:
		d.later(ctx, t, *due, *due.again)
	}
	d.letGoWhatCan(ctx)
	free := !t.busy
	d.mu.Unlock()
	d.announce(queued)
	if free && d.Freed != nil {
		d.Freed(due.Hook())
	}
}

func (d *Dispatcher) later(ctx context.Context, t *target, due Due, after time.Duration) {
	due.awaited, due.again = nil, nil
	cancelled := make(chan struct{})
	t.later = cancelled
	d.runs.Add(1)
	go func() {
		defer d.runs.Done()
		select {
		case <-time.After(after):
			d.mu.Lock()
			still := t.later == cancelled
			if still {
				t.later = nil
			}
			d.mu.Unlock()
			if still {
				d.Submit(ctx, due)
			}
		case <-cancelled:
		case <-ctx.Done():
		}
	}()
}

func (d *Dispatcher) Busy(name string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[name]
	return t != nil && t.busy
}

func (d *Dispatcher) Waiting() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for name, t := range d.targets {
		if t.queued != nil || len(t.pending) > 0 || t.later != nil || slices.ContainsFunc(d.held, func(h *Due) bool { return h.Hook() == name }) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (d *Dispatcher) Drop(name string) []Due {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[name]
	if t == nil {
		return nil
	}
	t.noLater()
	var dropped []Due
	for _, p := range t.pending {
		p.ended(ErrDropped)
		dropped = append(dropped, *p)
	}
	t.pending = nil
	if t.queued == nil {
		return dropped
	}
	d.queue = slices.DeleteFunc(d.queue, func(q *Due) bool { return q == t.queued })
	t.queued.ended(ErrDropped)
	dropped = append([]Due{*t.queued}, dropped...)
	t.queued = nil
	t.ended(d)
	return dropped
}

func (d *Dispatcher) Stop(ctx context.Context, name string, cause error) bool {
	d.mu.Lock()
	t := d.targets[name]
	if t == nil || t.halt == nil {
		d.mu.Unlock()
		return false
	}
	t.halt(cause)
	if t.idle == nil {
		t.idle = make(chan struct{})
	}
	idle := t.idle
	d.mu.Unlock()
	select {
	case <-idle:
	case <-ctx.Done():
	}
	return true
}

func (d *Dispatcher) Wait() { d.runs.Wait() }

func (d *Dispatcher) Close() {
	d.mu.Lock()
	d.closing = true
	d.letGo(cmp.Or(d.Ctx, context.Background()), func(Turn) bool { return true })
	d.mu.Unlock()
	d.Wait()
}

func (d *Dispatcher) closed() bool {
	if !d.closing {
		return false
	}
	for _, t := range d.targets {
		if t.busy {
			return false
		}
	}
	return true
}
