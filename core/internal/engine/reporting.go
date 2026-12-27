package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
)

func (g *graph) reporter[A compares[A]](of thing, d deed, tells func(was, is A) news, on snapshotsOf[A]) {
	own(g, of, d, []fromSnapshot{on.changes()}, func(_ context.Context, _ *App, due dispatch.Due) (toOutside, error) {
		return toOutside{do: func(_ context.Context, tell func(news) error) (told bool, err error) {
			for _, a := range snapshotsIn[A](due) {
				if n := tells(a.was, a.is); len(n.lines)+len(n.notices) > 0 {
					if told, err = true, tell(n); err != nil {
						break
					}
				}
			}
			return told, err
		}}, nil
	})
}

func toLog(was, is statusSnapshot) news { return news{lines: reporters.Logged(was.snap, is.snap)} }

func (g *graph) toNotify(_, is statusSnapshot) news {
	return news{notices: slices.DeleteFunc(reporters.Told(is.snap, g.notifyTool().told()), func(n reporters.Notice) bool { return n.Red && !g.app.failureNotifications() })}
}
