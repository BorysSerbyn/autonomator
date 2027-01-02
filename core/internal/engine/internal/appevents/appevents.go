package appevents

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

var Stream = streams.Stream{Name: "app-events", Mode: streams.ModeLive, Events: streams.Events{
	{Type: "notification", Label: "the app notifies"},
	{Type: "status", Label: "the app's health changes"},
}}

const Slack = time.Hour

type Heard struct {
	Status        *runstatus.Snapshot
	Notifications []notifications.Standing
}

type healthChange struct {
	Health  runstatus.Health   `json:"health"`
	Reasons []runstatus.Reason `json:"reasons"`
}

func Tell(cursor string, now time.Time, hear func(func(Heard) error) error, tell func(streams.Read)) error {
	newest, err := time.Parse(time.RFC3339Nano, cursor)
	first := err != nil
	if first {
		newest = now
		tell(readUpTo(now))
	}
	since := newest.Add(-Slack)
	if forgotten := now.Add(-streams.SeenFor); since.Before(forgotten) {
		since = forgotten
	}
	var told map[string]bool
	var h health
	return hear(func(heard Heard) error {
		was := told
		told = map[string]bool{}
		for _, n := range heard.Notifications {
			told[n.ID] = true
			if was == nil && (first || n.At.Before(since)) || was[n.ID] {
				continue
			}
			ev, err := event(n.ID, "notification", n.At, n.Notification)
			if err != nil {
				return err
			}
			is := streams.Read{At: time.Now()}
			if n.At.After(newest) {
				newest = n.At
				is = readUpTo(newest)
			}
			is.Events = append(is.Events, ev)
			tell(is)
		}
		if st := heard.Status; h.changed(st) {
			at := st.UpdatedAt
			ev, err := event("status:"+at.Format(time.RFC3339Nano), "status", at, healthChange{Health: st.Head().Status.Health, Reasons: append([]runstatus.Reason{}, st.Reaching()...)})
			if err != nil {
				return err
			}
			tell(streams.Read{At: time.Now(), Events: []occurrence.Observed{ev}})
		}
		return nil
	})
}

func readUpTo(at time.Time) streams.Read {
	return streams.Read{At: time.Now(), Cursor: new(at.Format(time.RFC3339Nano))}
}

func event(id, kind string, at time.Time, says any) (is occurrence.Observed, err error) {
	is = occurrence.Observed{ID: id, Type: kind, At: at, Stream: Stream.Name}
	raw, err := json.Marshal(says)
	if err == nil {
		err = json.Unmarshal(raw, &is.Data)
	}
	return is, err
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
