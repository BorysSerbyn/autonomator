package appevents

import (
	"bufio"
	"bytes"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func printed(t *testing.T, cursor string, now time.Time, heard ...Heard) (events []occurrence.Observed, cursors []string) {
	t.Helper()
	var b bytes.Buffer
	err := Print(&b, cursor, now, func(hear func(Heard) error) error {
		for _, h := range heard {
			if err := hear(h); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for in := bufio.NewScanner(&b); in.Scan(); {
		ev, c, err := streams.ParseLine(in.Bytes(), now)
		switch {
		case err != nil:
			t.Fatalf("%s: %v", in.Text(), err)
		case c != nil:
			cursors = append(cursors, *c)
		default:
			events = append(events, *ev)
		}
	}
	return events, cursors
}

type judgedNode struct {
	runstatus.Node
	held bool
}

func node(key string, health runstatus.Health, held bool) judgedNode {
	n := judgedNode{Node: runstatus.Node{Key: key, Status: runstatus.NodeStatus{Health: health}}, held: held}
	if health != runstatus.HealthOK {
		n.Problems = []runstatus.Reason{{Text: key + " is wrong", Health: health}}
	}
	return n
}

func status(health runstatus.Health, at time.Time, nodes ...judgedNode) *runstatus.Snapshot {
	s := &runstatus.Snapshot{UpdatedAt: at, Held: map[string]bool{}}
	for _, n := range nodes {
		s.Nodes = append(s.Nodes, n.Node)
		s.Held[n.Key] = n.held
	}
	s.Nodes[0].Status.Health = health
	return s
}

func TestARestartPrintsWhatTheRunnerMayHaveMissedAndNoHealthItHad(t *testing.T) {
	now := time.Now()
	cursor := now.Add(-2 * time.Hour)
	note := func(id string, at time.Time) notifications.Standing {
		return notifications.Standing{Notification: notifications.Notification{ID: id, At: at, Title: id}}
	}
	red := status(runstatus.HealthError, now, node("core", runstatus.HealthError, false))
	events, cursors := printed(t, cursor.Format(time.RFC3339Nano), now,
		Heard{Status: red, Notifications: []notifications.Standing{
			note("late", cursor.Add(-time.Minute)), note("long-before", cursor.Add(-2*Slack)), note("new", now)}},
		Heard{Status: red, Notifications: []notifications.Standing{note("late", cursor.Add(-time.Minute)), note("new", now)}})
	if len(events) != 2 || events[0].ID != "late" || events[1].ID != "new" || len(cursors) != 1 {
		t.Fatalf("events %+v, cursors %q", events, cursors)
	}

	stale := now.Add(-2 * streams.SeenFor)
	if events, _ := printed(t, stale.Format(time.RFC3339Nano), now, Heard{Status: red, Notifications: []notifications.Standing{
		note("forgotten", now.Add(-streams.SeenFor-time.Hour))}}); len(events) != 0 {
		t.Fatalf("printed one older than the runner remembers: %+v", events)
	}
}

func TestWhatTurnsOutRedAsItsFirstReadAfterAStartIsntTold(t *testing.T) {
	now := time.Now()
	unread := status(runstatus.HealthOK, now, node("core", runstatus.HealthOK, false), node("stream:cal", runstatus.HealthOK, false))
	unread.StillToRead = map[string]bool{"stream:cal": true}
	events, _ := printed(t, now.Format(time.RFC3339Nano), now,
		Heard{Status: unread},
		Heard{Status: status(runstatus.HealthError, now.Add(time.Second), node("core", runstatus.HealthOK, false), node("stream:cal", runstatus.HealthError, false))},
		Heard{Status: status(runstatus.HealthOK, now.Add(2*time.Second), node("core", runstatus.HealthOK, false), node("stream:cal", runstatus.HealthOK, false))})
	if len(events) != 1 || events[0].Data["health"] != string(runstatus.HealthOK) {
		t.Fatalf("%+v", events)
	}
}

func TestHealthIsToldOnceNothingThatChangedIsHeld(t *testing.T) {
	now := time.Now()
	events, _ := printed(t, now.Format(time.RFC3339Nano), now,
		Heard{Status: status(runstatus.HealthOK, now, node("core", runstatus.HealthOK, true), node("automation:r", runstatus.HealthOK, true))},
		Heard{Status: status(runstatus.HealthError, now.Add(time.Second), node("core", runstatus.HealthOK, false), node("automation:r", runstatus.HealthError, false))},
		Heard{Status: status(runstatus.HealthOK, now.Add(2*time.Second), node("core", runstatus.HealthOK, false), node("automation:r", runstatus.HealthOK, true))},
		Heard{Status: status(runstatus.HealthOK, now.Add(3*time.Second), node("core", runstatus.HealthOK, false), node("automation:r", runstatus.HealthOK, false))},
		Heard{Status: status(runstatus.HealthAttention, now.Add(4*time.Second), node("core", runstatus.HealthAttention, false), node("automation:r", runstatus.HealthOK, false))})
	recovered := "status:" + now.Add(3*time.Second).Format(time.RFC3339Nano)
	if len(events) != 2 || events[0].ID != recovered || events[0].Data["health"] != string(runstatus.HealthOK) || events[1].Data["health"] != string(runstatus.HealthAttention) {
		t.Fatalf("%+v", events)
	}
}
