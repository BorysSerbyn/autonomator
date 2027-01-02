package dispatcher

import (
	"cmp"
	"context"
	"strings"
	"time"
)

type Work interface {
	Does(ctx context.Context, starts func() error) error
	IsOver(why error)
}

type Way struct {
	OneAtATime  bool
	AfterOthers bool
	SoonestBy   time.Time
}

type Queued[Is any] struct {
	Of, Name string
	Way      Way
	Work     Work
	Is       Is
	Held     string
}

type job[Is any] struct {
	Listed[Is]
	hasItsTurn bool
	waitsAnew  bool
	under      context.Context
	halt       context.CancelCauseFunc
	over       chan struct{}
}

func (j *job[Is]) waits() bool { return !j.hasItsTurn && j.Standing != Over }

func order[Is any](a, b *job[Is]) int {
	return cmp.Or(cmp.Compare(a.Way.rank(), b.Way.rank()), a.Way.SoonestBy.Compare(b.Way.SoonestBy), a.Came.Compare(b.Came), strings.Compare(a.Of, b.Of))
}

func (is Way) rank() int {
	switch {
	case is.AfterOthers:
		return 2
	case is.SoonestBy.IsZero():
		return 1
	}
	return 0
}
