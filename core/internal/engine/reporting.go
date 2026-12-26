package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
)

func (g *graph) reporter[A answer[A]](of thing, d deed, tells func(was, is A) news, first signalOf[A], more ...signalOf[A]) {
	var on []fromSignal
	for _, s := range append([]signalOf[A]{first}, more...) {
		on = append(on, s.changes())
	}
	own(g, of, d, on, func(_ context.Context, _ *App, due dispatch.Due) (toOutside, error) {
		return toOutside{tells: func(yield func(news) bool) {
			for _, a := range answersIn[A](due) {
				if !yield(tells(a.was, a.is)) {
					return
				}
			}
		}}, nil
	})
}

func toLog(was, is statusAnswer) news { return news{lines: reporters.Logged(was.snap, is.snap)} }

func (g *graph) toNotify(_, is statusAnswer) news {
	return news{notices: slices.DeleteFunc(reporters.Told(is.snap, g.notifyTool().told()), func(n reporters.Notice) bool { return n.Red && !g.app.failureNotifications() })}
}
