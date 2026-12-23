package engine

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const (
	formerRead      = "read"
	formerLastEvent = "the last event from before this log"
)

type formerStreamRead struct {
	Seen        map[string]time.Time `json:"seen"`
	Cursor      string               `json:"cursor"`
	LastEventAt *time.Time           `json:"lastEventAt"`
	Error       string               `json:"error"`
	ErrorSays   said.Text            `json:"errorSays"`
}

func streamsRememberInTheirLogs(a *App, _ secrets.Store) error {
	l := a.Layout
	var left []error
	for path, states := range l.streamsSaved() {
		held := slices.DeleteFunc(slices.Sorted(maps.Keys(states)), func(key string) bool { return !strings.HasPrefix(key, streamKey) || !hasRead(states[key]) })
		if len(held) == 0 {
			continue
		}
		if a.graph != nil {
			return leftAsIs(errWaitsForStart)
		}
		for _, key := range held {
			entry, err := l.readIntoLog(key, states[key])
			if err != nil {
				what := fmt.Sprintf("where the stream %s had read to couldn't be moved to its log, so it starts afresh: %v", strings.TrimPrefix(key, streamKey), err)
				if err := l.setAside(path, true, what); err != nil {
					left = append(left, leftAsIs(err))
					continue
				}
			}
			if states[key] = entry; entry == nil {
				delete(states, key)
			}
		}
		left = append(left, l.saveStreams(path, states))
	}
	return errors.Join(left...)
}

func hasRead(raw json.RawMessage) bool {
	var entry atomicfile.States
	return json.Unmarshal(raw, &entry) == nil && entry[formerRead] != nil
}

func (l Layout) streamsSaved() map[string]atomicfile.States {
	out := map[string]atomicfile.States{}
	if states, err := atomicfile.ReadStates(l.State()); err == nil {
		out[l.State()] = states
	}
	for key, raw := range l.savedOfThings() {
		out[l.StateOf(key)] = atomicfile.States{key: raw}
	}
	return out
}

func (l Layout) saveStreams(path string, states atomicfile.States) error {
	if path == l.State() {
		return atomicfile.Save(path, states)
	}
	for _, entry := range states {
		return atomicfile.WriteJSON(path, entry)
	}
	return os.Remove(path)
}

func (l Layout) readIntoLog(key string, raw json.RawMessage) (rest json.RawMessage, err error) {
	var entry atomicfile.States
	var read formerStreamRead
	err = errors.Join(json.Unmarshal(raw, &entry), json.Unmarshal(entry[formerRead], &read))
	name := strings.TrimPrefix(key, streamKey)
	_, own := builtIn(name)
	thing := l.isAThing(key)
	if err == nil && (own || thing) {
		err = read.into(l.Seen(name))
	}
	delete(entry, formerRead)
	if failing := cmp.Or(read.Error, read.ErrorSays.String()); thing && failing != "" {
		entry["failing"], _ = json.Marshal(failing)
	}
	if len(entry) > 0 {
		rest, _ = json.Marshal(entry)
	}
	return rest, err
}

func (r formerStreamRead) into(dir string) error {
	log, err := streams.OpenSeen(dir)
	if err != nil {
		logf("%s can't all be read: %v", dir, err)
	}
	now := time.Now()
	var errs []error
	file := func(id string, at time.Time) {
		_, err := log.New([]occurrence.Observed{{ID: id}}, at)
		errs = append(errs, err)
	}
	for _, id := range slices.SortedFunc(maps.Keys(r.Seen), func(x, y string) int { return r.Seen[x].Compare(r.Seen[y]) }) {
		if now.Sub(r.Seen[id]) <= streams.SeenFor {
			file(id, r.Seen[id])
		}
	}
	if last := log.LastEventAt(); r.LastEventAt != nil && (last == nil || last.Before(*r.LastEventAt)) {
		file(formerLastEvent, *r.LastEventAt)
	}
	if log.Cursor() == "" {
		errs = append(errs, log.MoveTo(r.Cursor, now))
	}
	return errors.Join(errs...)
}
