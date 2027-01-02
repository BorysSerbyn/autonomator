package dispatcher

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/going"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/state"
)

type Dispatcher struct {
	Going *going.Count
	Under func() context.Context
	Write func(by context.Context, write func(w state.Write) error) error
	Moved func(jobsOf ...string)
}

type Job struct {
	taken func(ctx context.Context) error
	asked string
}

func AtOnce(does func(ctx context.Context) error) Job { return Job{taken: does} }

func (j Job) OnceFor(request string) Job {
	j.asked = request
	return j
}

func (j Job) Asked() (request string) { return j.asked }

func (j Job) IsNone() bool { return j.taken == nil }

func (d *Dispatcher) Takes(ctx context.Context, j Job) error {
	if j.IsNone() {
		return nil
	}
	return j.taken(ctx)
}
