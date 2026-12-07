package engine

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

func notifyTurnedRed(a *App, now time.Time) {
	var turned []runstatus.Reason
	err := atomicfile.Locked(a.Layout.Red(), func() error {
		s, err := runstatus.Load(a.Layout.RunStatus())
		if err != nil {
			return err
		}
		red := s.Red(now)
		var was []string
		raw, err := os.ReadFile(a.Layout.Red())
		fresh := err != nil || json.Unmarshal(raw, &was) != nil
		if fresh {
			was = slices.Collect(maps.Keys(red))
		}
		for key := range held(s) {
			if _, ok := red[key]; !ok && slices.Contains(was, key) {
				red[key] = runstatus.Reason{}
			}
		}
		paused := pausedWatchers(a)
		is := slices.Sorted(maps.Keys(red))
		for _, key := range is {
			if !slices.Contains(was, key) && !paused[red[key].Watcher] {
				turned = append(turned, red[key])
			}
		}
		if !fresh && slices.Equal(slices.Sorted(slices.Values(was)), is) {
			return nil
		}
		return atomicfile.WriteJSON(a.Layout.Red(), is)
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not check what turned red:", err)
		return
	}
	if vals, err := a.Settings(); err == nil && !vals.Bool("runs.failure-notifications") {
		return
	}
	for _, why := range turned {
		body := why.Detail
		if r := []rune(body); len(r) > 240 {
			body = string(r[:240]) + "…"
		}
		_, err := addNotification(a.Layout, notifications.Notification{
			Kind: notifications.KindFailure, Title: why.Text, Body: body,
			Routine: why.Routine, Hook: why.Hook, Run: why.Run, Watcher: why.Watcher,
		}, now)
		if err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not record a notification:", err)
		}
	}
}

func held(s *runstatus.Status) map[string]bool {
	out := map[string]bool{}
	for prefix, list := range map[string][]runstatus.Routine{"routine:": s.Routines, "hook:": s.Hooks} {
		for _, r := range list {
			if !r.Enabled || r.LastRun != nil && (r.LastRun.Outcome == runstatus.OutcomeRunning || r.LastRun.Outcome == runstatus.OutcomeQueued) {
				out[prefix+r.Name] = true
			}
		}
	}
	return out
}

func pausedWatchers(a *App) map[string]bool {
	out := map[string]bool{}
	set, err := watchers.Load(a.Layout.Watchers())
	if err != nil {
		return out
	}
	for _, w := range set.Watchers {
		if on, err := a.WatcherEnabled(w); err == nil && !on {
			out[w.Name] = true
		}
	}
	return out
}
