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

type redSince struct {
	Told  bool   `json:"told,omitempty"`
	After string `json:"after,omitempty"`
}

func notifyTurnedRed(a *App, now time.Time) {
	tell := true
	if vals, err := a.Settings(); err == nil && !vals.Bool("runs.failure-notifications") {
		tell = false
	}
	var turned, recovered []runstatus.Reason
	var s *runstatus.Status
	err := atomicfile.Locked(a.Layout.Red(), func() error {
		var err error
		if s, err = runstatus.Load(a.Layout.RunStatus()); err != nil {
			return err
		}
		red := s.Red()
		was, fresh := readRed(a.Layout.Red())
		if fresh {
			for key := range red {
				was[key] = redSince{}
			}
		}
		for key := range held(s) {
			if _, ok := red[key]; !ok {
				if _, ok := was[key]; ok {
					red[key] = runstatus.Reason{}
				}
			}
		}
		streams := streamsOn(a)
		is := map[string]redSince{}
		for _, key := range slices.Sorted(maps.Keys(red)) {
			if since, ok := was[key]; ok {
				is[key] = since
				continue
			}
			on, ok := streams[red[key].Stream]
			since := redSince{Told: tell && (!ok || on), After: lastFinished(s, key)}
			if since.Told {
				turned = append(turned, red[key])
			}
			is[key] = since
		}
		for _, key := range slices.Sorted(maps.Keys(was)) {
			if _, ok := is[key]; !ok && was[key].Told && tell {
				recovered = append(recovered, recovery(s, streams, key, was[key].After)...)
			}
		}
		if !fresh && maps.Equal(was, is) {
			return nil
		}
		return atomicfile.WriteJSON(a.Layout.Red(), is)
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not check what turned red:", err)
		return
	}
	for _, why := range recovered {
		if _, err := addNotification(a.Layout, notifications.Notification{Source: notifications.SourceSystem, Title: why.Text, Target: why.Target}, time.Now); err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not record a notification:", err)
		}
	}
	for _, why := range turned {
		_, err := addNotification(a.Layout, notifications.Notification{
			Source: notifications.SourceSystem, Title: why.Text, Body: systemBody(failure(s, why)), Target: why.Target,
		}, time.Now)
		if err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not record a notification:", err)
		}
	}
}

func failure(s *runstatus.Status, why runstatus.Reason) string {
	for _, e := range s.Entries {
		if why.Failed && e.Name == why.Hook && e.LastRun != nil && e.LastRun.Reason != "" {
			return e.LastRun.Reason
		}
	}
	return why.Detail
}

func readRed(path string) (map[string]redSince, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return map[string]redSince{}, true
	}
	var was map[string]redSince
	if json.Unmarshal(raw, &was) == nil && was != nil {
		return was, false
	}
	var keys []string
	if json.Unmarshal(raw, &keys) != nil {
		return map[string]redSince{}, true
	}
	was = map[string]redSince{}
	for _, key := range keys {
		was[key] = redSince{}
	}
	return was, false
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

func statusEntry(s *runstatus.Status, key string) *runstatus.Entry {
	name, ok := strings.CutPrefix(key, "routine:")
	i := slices.IndexFunc(s.Entries, func(r runstatus.Entry) bool { return r.Name == name })
	if !ok || i < 0 {
		return nil
	}
	return &s.Entries[i]
}

func lastFinished(s *runstatus.Status, key string) string {
	r := statusEntry(s, key)
	if r == nil || r.LastRun == nil || r.LastRun.Outcome == runstatus.OutcomeRunning || r.LastRun.Outcome == runstatus.OutcomeQueued {
		return ""
	}
	return r.LastRun.ID
}

func recovery(s *runstatus.Status, streams map[string]bool, key, after string) []runstatus.Reason {
	if name, ok := strings.CutPrefix(key, "stream:"); ok && streams[name] {
		return []runstatus.Reason{{Target: runstatus.Target{Stream: name}.Aimed(""), Text: name + " recovered"}}
	}
	r := statusEntry(s, key)
	if r == nil || r.LastRun == nil || r.LastRun.Outcome != runstatus.OutcomeSuccess || r.LastRun.ID == after {
		return nil
	}
	t := runstatus.Target{Hook: r.Name, Section: r.Section, Run: r.LastRun.ID}
	return []runstatus.Reason{{Target: t.Aimed(""), Text: r.Name + " recovered"}}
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

func systemBody(s string) string {
	if r := []rune(s); len(r) > 240 {
		return string(r[:240]) + "…"
	}
	return s
}
