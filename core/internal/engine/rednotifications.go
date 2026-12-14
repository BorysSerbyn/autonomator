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
	var turned, recovered []runstatus.Reason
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
		streams := streamsOn(a)
		is := slices.Sorted(maps.Keys(red))
		for _, key := range is {
			if on, ok := streams[red[key].Stream]; !slices.Contains(was, key) && (!ok || on) {
				turned = append(turned, red[key])
			}
		}
		for _, key := range slices.Sorted(slices.Values(was)) {
			if _, ok := red[key]; !ok {
				recovered = append(recovered, recovery(s, streams, key)...)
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
	for _, why := range recovered {
		if _, err := addNotification(a.Layout, notifications.Notification{Source: notifications.SourceSystem, Title: why.Text, Target: why.Target}, now); err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not record a notification:", err)
		}
	}
	for _, why := range turned {
		body := why.Detail
		if r := []rune(body); len(r) > 240 {
			body = string(r[:240]) + "…"
		}
		_, err := addNotification(a.Layout, notifications.Notification{
			Source: notifications.SourceSystem, Title: why.Text, Says: why.Says, Body: body, BodySays: why.DetailSays, Target: why.Target,
		}, now)
		if err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not record a notification:", err)
		}
	}
}

func held(s *runstatus.Status) map[string]bool {
	out := map[string]bool{}
	for _, r := range s.Entries {
		if !r.Enabled || r.LastRun != nil && (r.LastRun.Outcome == runstatus.OutcomeRunning || r.LastRun.Outcome == runstatus.OutcomeQueued) {
			out["routine:"+r.Name] = true
		}
	}
	return out
}

func recovery(s *runstatus.Status, streams map[string]bool, key string) []runstatus.Reason {
	if name, ok := strings.CutPrefix(key, "stream:"); ok && streams[name] {
		return []runstatus.Reason{{Target: runstatus.Target{Stream: name}.Aimed(""), Text: name + " recovered"}}
	}
	name, ok := strings.CutPrefix(key, "routine:")
	i := slices.IndexFunc(s.Entries, func(r runstatus.Entry) bool { return r.Name == name })
	if !ok || i < 0 || s.Entries[i].TurnOn {
		return nil
	}
	t := runstatus.Target{Hook: name, Section: s.Entries[i].Section}
	if run := s.Entries[i].LastRun; run != nil {
		t.Run = run.ID
	}
	return []runstatus.Reason{{Target: t.Aimed(""), Text: name + " recovered"}}
}

func streamsOn(a *App) map[string]bool {
	out := map[string]bool{}
	installations, _, err := Streams.load(a.Layout)
	if err != nil {
		return out
	}
	for _, x := range installations {
		on, err := a.Enabled(x)
		out[x.Name()] = err != nil || on
	}
	return out
}
