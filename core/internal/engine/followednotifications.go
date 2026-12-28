package engine

import (
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
)

func (n *appNode) gathersNotifications(g *graph) {
	sent := evaluating.State(partOf((&notifyTool{}).Key(), theNotices), func() []reporters.Notice { return g.notifyTool().notices().Kept() })
	n.notifications = g.evaluator(n, "notifications with the remotes'", evaluating.Of3(sent,
		alongLines(&n.lines, func(x keepsWaitingNotices) evaluating.Input[*[]string] { return &x.waitingNotices().held }),
		alongLines(&n.lines, func(x *remoteNode) evaluating.Input[*remoteState] { return &x.state }), notificationsWithRemotes))
}

func alongLines[N statustree.Node, V any](lines evaluating.Input[*pointers[line]], of func(N) evaluating.Input[V]) evaluating.Input[[]V] {
	return evaluating.Each(lines, func(along *pointers[line]) (each []evaluating.Input[V]) {
		for _, l := range along.each() {
			if x, is := l.to.(N); is {
				each = append(each, of(x))
			}
		}
		return each
	})
}

func notificationsWithRemotes(sent []reporters.Notice, waiting []*[]string, remotes []*remoteState) *notifications.File {
	f := standing(sent, waiting)
	for _, r := range remotes {
		for _, n := range r.notes.Notifications {
			n.Qualify(r.followed.Name)
			f.Notifications = append(f.Notifications, n)
		}
	}
	return f
}

func standing(sent []reporters.Notice, waiting []*[]string) *notifications.File {
	waits := map[string]bool{}
	for _, ids := range waiting {
		if ids != nil {
			for _, id := range *ids {
				waits[id] = true
			}
		}
	}
	f := &notifications.File{Notifications: []notifications.Standing{}}
	for _, n := range announced(sent) {
		f.Notifications = append(f.Notifications, notifications.Standing{Notification: n, Waiting: waits[n.ID]})
	}
	return f
}

func (g *graph) notificationsNow() (is *notifications.File, err error) {
	g.writer.betweenChanges(func() { is = evaluating.Now(g.theApp().notifications) })
	return is, nil
}

func (g *graph) among(kept *notifications.File, which notifications.Which) (*notifications.File, error) {
	if which.Remote != "" && g.remoteNode(which.Remote) == nil {
		return nil, fmt.Errorf("no remote %q", which.Remote)
	}
	out := &notifications.File{Notifications: []notifications.Standing{}}
	for _, n := range kept.Notifications {
		if from, _ := remote.Split(n.ID); from == which.Remote || which.Remote == "" && !which.Own {
			out.Notifications = append(out.Notifications, n)
		}
	}
	if !which.Older || which.Remote != "" {
		return out, nil
	}
	inMemory := map[string]bool{}
	for _, n := range out.Notifications {
		inMemory[n.ID] = true
	}
	all, err := g.notifyTool().notices().From(time.Time{})
	older := slices.DeleteFunc(standing(all, nil).Notifications, func(n notifications.Standing) bool { return inMemory[n.ID] })
	out.Notifications = append(older, out.Notifications...)
	return out, err
}
