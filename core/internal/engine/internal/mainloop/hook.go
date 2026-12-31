package mainloop

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Hook interface {
	Name() string
	Way() Way
	Step() int
	Fire(ctx context.Context, by Fired) error
}

type Way struct {
	Turn      Turn
	AtMost    time.Duration
	EachAlone bool
}

type Trigger interface {
	Fires() Hook
	Hears(part string) bool
}

type Fired struct {
	Observed []occurrence.Observed
	ByHand   bool
	Because  []*passing.Change
	again    *time.Duration
}

func (f Fired) Again(after time.Duration) {
	if f.again != nil {
		*f.again = after
	}
}
