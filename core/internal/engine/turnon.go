package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

type WatcherReview struct {
	Watcher   *watchers.Watcher
	Trusted   bool
	Untrusted string
	Changes   []string
	Approval  *trust.Approval
}

func (a *App) HookWatcherReview(name string) WatcherReview {
	var r WatcherReview
	w, err := a.FindWatcher(name)
	if err != nil {
		r.Untrusted = err.Error()
		return r
	}
	r.Watcher = &w
	rv, err := a.Review(WatcherItem(w))
	switch {
	case err != nil:
		r.Untrusted = err.Error()
	case !rv.Known:
		r.Untrusted, r.Approval = "not trusted yet", &rv.Approval
	case !rv.Trusted:
		r.Untrusted, r.Changes, r.Approval = "changed since it was trusted", rv.Changes, &rv.Approval
	default:
		r.Changes, r.Trusted = rv.Changes, true
	}
	return r
}

type SignInNeed struct {
	Name string `json:"name"`
	Kind string `json:"kind" jsonschema:"enum=remote,enum=local,enum=in-process,enum=api-key,enum=token,enum=program,enum=hook,enum=watcher"`
}

func (a *App) SignInsNeeded(x *Hook) []SignInNeed {
	wanted := x.signIns()
	var out []SignInNeed
	signIns := a.SignIns()
	for _, w := range wanted {
		if s, ok := signIns.FindOf(w.Name, w.Kind); ok && signIns.Missing(s) && !slices.Contains(out, SignInNeed{s.Name, s.Kind}) {
			out = append(out, SignInNeed{s.Name, s.Kind})
		}
	}
	return out
}

func (a *App) NeedsTurnOn(x *Hook) bool {
	if why, err := a.Untrusted(x); err != nil || why != "" {
		return true
	}
	c, err := a.RunConfig(x)
	if err != nil {
		return true
	}
	t, _ := x.trigger.turnOn(a, x, c)
	return t.needed
}

func (a *App) TrustWith(name string, approval *trust.Approval, watcher *WatcherReview) error {
	approve := map[string]trust.Approval{}
	if approval != nil {
		approve[name] = *approval
	}
	if watcher != nil && watcher.Approval != nil {
		approve[watcher.Watcher.Name] = *watcher.Approval
	}
	if len(approve) == 0 {
		return nil
	}
	return a.TrustStore().Trust(approve, time.Now())
}
