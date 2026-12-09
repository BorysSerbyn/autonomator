package engine

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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
		for i, key := range was {
			if name, ok := strings.CutPrefix(key, "watcher:"); ok {
				was[i] = "stream:" + name
			}
		}
		if fresh {
			was = slices.Collect(maps.Keys(red))
		}
		for key := range held(s) {
			if _, ok := red[key]; !ok && slices.Contains(was, key) {
				red[key] = runstatus.Reason{}
			}
		}
		paused := pausedStreams(a)
		is := slices.Sorted(maps.Keys(red))
		for _, key := range is {
			if !slices.Contains(was, key) && !paused[red[key].Stream] {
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
			Routine: why.Routine, Hook: why.Hook, Run: why.Run, Stream: why.Stream,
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

func pausedStreams(a *App) map[string]bool {
	out := map[string]bool{}
	items, _, err := streamStore.load(a.Layout)
	if err != nil {
		return out
	}
	for _, x := range items {
		if on, err := a.Enabled(x); err == nil && !on {
			out[x.Name()] = true
		}
	}
	return out
}
