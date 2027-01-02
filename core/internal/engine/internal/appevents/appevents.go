package appevents

import (
	"encoding/json"
	"io"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

var Stream = streams.Stream{Name: "app-events", Mode: streams.ModeLive, LineCap: serve.MaxMessage, Events: streams.Events{
	{Type: "notification", Label: "the app notifies"},
	{Type: "status", Label: "the app's health changes"},
}}

const Slack = time.Hour

type Heard struct {
	Status        *runstatus.Snapshot
	Notifications []notifications.Standing
}

type event struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	At   string `json:"at"`
	Data any    `json:"data"`
}

type healthChange struct {
	Health  runstatus.Health   `json:"health"`
	Reasons []runstatus.Reason `json:"reasons"`
}

func Print(w io.Writer, cursor string, now time.Time, hear func(func(Heard) error) error) error {
	out := json.NewEncoder(w)
	moved := func(t time.Time) error { return out.Encode(map[string]string{"cursor": t.Format(time.RFC3339Nano)}) }
	newest, err := time.Parse(time.RFC3339Nano, cursor)
	first := err != nil
	if first {
		newest = now
		if err := moved(now); err != nil {
			return err
		}
	}
	since := newest.Add(-Slack)
	if forgotten := now.Add(-streams.SeenFor); since.Before(forgotten) {
		since = forgotten
	}
	var printed map[string]bool
	var h health
	return hear(func(heard Heard) error {
		was := printed
		printed = map[string]bool{}
		for _, n := range heard.Notifications {
			printed[n.ID] = true
			if was == nil && (first || n.At.Before(since)) || was[n.ID] {
				continue
			}
			if err := out.Encode(event{ID: n.ID, Type: "notification", At: n.At.Format(time.RFC3339Nano), Data: n.Notification}); err != nil {
				return err
			}
			if n.At.After(newest) {
				newest = n.At
				if err := moved(newest); err != nil {
					return err
				}
			}
		}
		if st := heard.Status; h.changed(st) {
			at := st.UpdatedAt.Format(time.RFC3339Nano)
			return out.Encode(event{ID: "status:" + at, Type: "status", At: at, Data: healthChange{Health: st.Head().Status.Health, Reasons: append([]runstatus.Reason{}, st.Reaching()...)}})
		}
		return nil
	})
}

type health struct {
	told   runstatus.Health
	nodes  map[string][]runstatus.Reason
	unread map[string]bool
}

func (h *health) changed(st *runstatus.Snapshot) bool {
	if st == nil || gathering(st) {
		return false
	}
	health := st.Head().Status.Health
	if h.nodes != nil && health != h.told {
		for _, n := range st.Nodes {
			if st.Held[n.Key] && !slices.Equal(h.nodes[n.Key], n.Problems) {
				return false
			}
		}
	}
	changed := h.nodes != nil && health != h.told && !h.wasOnlyRead(st)
	h.told, h.nodes, h.unread = health, map[string][]runstatus.Reason{}, st.StillToRead
	for _, n := range st.Nodes {
		h.nodes[n.Key] = n.Problems
	}
	return changed
}

func (h *health) wasOnlyRead(st *runstatus.Snapshot) (read bool) {
	for _, n := range st.Nodes {
		if slices.Equal(h.nodes[n.Key], n.Problems) {
			continue
		}
		if !h.unread[n.Key] {
			return false
		}
		read = true
	}
	return read
}

func gathering(st *runstatus.Snapshot) bool {
	for _, n := range st.Nodes {
		if !st.Held[n.Key] {
			return false
		}
	}
	return len(st.Nodes) > 0
}
