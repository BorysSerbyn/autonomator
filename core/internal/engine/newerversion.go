package engine

import (
	"context"
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
)

func (n *dataFolder) readConvertedBy(_ context.Context, _ looper.Fired) (looper.Change[*dataFolder], error) {
	newer := n.g.app.Layout.migratedByNewer()
	return func(w looper.Write, n *dataFolder) error {
		if newer == nil {
			n.newer.Store(w, nil)
			return nil
		}
		return n.newer.Holds(w, newer)
	}, nil
}

var errConvertsNow = errors.New("what an earlier version left can be converted now")

func (n *dataFolder) stopToStartAgain() looper.Job {
	var why error
	if newer := n.newer.Load(); newer != nil {
		why = *newer
	} else if n.canGoOn.Load() != nil {
		why = errConvertsNow
	}
	if why == nil {
		return looper.Job{}
	}
	return looper.Do(func(context.Context) error { n.g.stopsFor(why); return nil })
}
