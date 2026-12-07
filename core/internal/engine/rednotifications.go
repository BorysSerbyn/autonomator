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
)

func notifyTurnedRed(a *App, now time.Time) {
	var turned []runstatus.Reason
	err := atomicfile.Locked(a.Layout.Red(), func() error {
		s, err := runstatus.Load(a.Layout.RunStatus())
		if err != nil {
			return err
		}
		var was []string
		if raw, err := os.ReadFile(a.Layout.Red()); err == nil {
			_ = json.Unmarshal(raw, &was)
		}
		red := s.Red(now)
		is := slices.Sorted(maps.Keys(red))
		for _, key := range is {
			if !slices.Contains(was, key) {
				turned = append(turned, red[key])
			}
		}
		if slices.Equal(was, is) {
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
