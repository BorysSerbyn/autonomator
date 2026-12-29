package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

const whatFollowsWithin = time.Minute

var errStillFollows = errors.New("what follows is still going on after a minute")

type waiter struct {
	follows bool
	is      any
	over    func()
	done    chan struct{}
	mu      sync.Mutex
	left    int
	errs    []error
}

type awaiting struct {
	*waiter
	asked bool
}

func (w *waiter) begins(jobs int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.left += jobs
}

func (w awaiting) ended(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.asked && err != nil {
		w.errs = append(w.errs, err)
	}
	if w.left--; w.left == 0 {
		close(w.done)
		if w.over != nil {
			w.over()
		}
	}
}

type jobKey struct{}

func setOffBy(ctx context.Context, j *Job) context.Context {
	return context.WithValue(ctx, jobKey{}, j)
}

func (d *Dispatcher) awaitedBy(ctx context.Context) (by []awaiting, inAJob bool) {
	j, inAJob := ctx.Value(jobKey{}).(*Job)
	if !inAJob {
		return nil, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return j.followers(), true
}

func (j *Job) followers() (by []awaiting) {
	for _, w := range j.awaited {
		if once := (awaiting{waiter: w.waiter}); w.follows && !slices.Contains(by, once) {
			by = append(by, once)
		}
	}
	return by
}

func (t *target) letsGoOf(j *Job) {
	if t.stuck {
		j.ended(fmt.Errorf("can't %s: %w", j.Hook(), ErrStuck))
	}
}

func (j *Job) followedBy(next *Job) {
	already := j.followers()
	for _, w := range next.followers() {
		if !slices.Contains(already, w) {
			w.begins(1)
			j.awaited = append(j.awaited, w)
		}
	}
}

func (d *Dispatcher) Awaiting(by context.Context, jobs ...Job) (ended func(ctx context.Context) error) {
	return d.awaiting(by, false, jobs)
}

func (d *Dispatcher) AwaitingWhatFollows(by context.Context, jobs ...Job) (ended func(ctx context.Context) error) {
	return d.awaiting(by, true, jobs)
}

func (d *Dispatcher) awaiting(by context.Context, whatFollows bool, jobs []Job) (ended func(ctx context.Context) error) {
	followed, inAJob := d.awaitedBy(by)
	w := &waiter{follows: whatFollows && !inAJob, done: make(chan struct{})}
	if len(jobs) == 0 {
		close(w.done)
	}
	for _, of := range followed {
		of.begins(len(jobs))
	}
	w.begins(len(jobs))
	for i := range jobs {
		jobs[i].awaited = append(slices.Clone(followed), awaiting{w, true})
	}
	d.Take(jobs...)
	return func(ctx context.Context) error {
		var enough <-chan time.Time
		if w.follows {
			enough = time.After(whatFollowsWithin)
		}
		select {
		case <-w.done:
			return errors.Join(w.errs...)
		case <-enough:
			return errStillFollows
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
