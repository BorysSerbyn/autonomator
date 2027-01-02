package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
)

func (n *appNode) gathersNotifications(g *graph) {
	sent := evaluating.State(looper.PartOf((&notifyTool{}).Key(), theNotices), func() []reporters.Notice { return g.notifyTool().notices().Kept() })
	n.notifications = looper.Evaluator(n, "notifications with the remotes'", evaluating.Of3(sent,
		alongLines(n.ItsLines(), func(x keepsWaitingNotices) evaluating.Input[*[]string] { return &x.waitingNotices().held }),
		alongLines(n.ItsLines(), func(x *remoteNode) evaluating.Input[*remoteState] { return &x.state }), notificationsWithRemotes))
}

func notificationsWithRemotes(sent []reporters.Notice, waiting []*[]string, remotes []*remoteState) *gathered {
	all := &gathered{File: standing(sent, waiting)}
	for _, r := range remotes {
		for _, n := range r.notes.Notifications {
			n.Qualify(r.followed.Name)
			all.Notifications = append(all.Notifications, n)
		}
		all.remotes = append(all.remotes, r.followed.Name)
	}
	return all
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

func (g *graph) among(kept *gathered, which notifications.Which) (*notifications.File, error) {
	if which.Remote != "" && !slices.Contains(kept.remotes, which.Remote) {
		return nil, noRemote(which.Remote)
	}
	out := &notifications.File{Notifications: []notifications.Standing{}}
	for _, n := range kept.Notifications {
		if from, _ := remote.Split(n.ID); which.Includes(from) {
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
