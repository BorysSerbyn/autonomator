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

const formerRead = "read"

type formerStreamRead struct {
	Seen      map[string]time.Time `json:"seen"`
	Cursor    string               `json:"cursor"`
	Error     string               `json:"error"`
	ErrorSays said.Text            `json:"errorSays"`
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
				left = append(left, leftAsIs(fmt.Errorf("where the stream %s had read to couldn't be moved to its log: %w", strings.TrimPrefix(key, streamKey), err)))
				continue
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
	if states, err := l.readFormerState(); err == nil {
		out[l.formerState()] = states
	}
	for key, raw := range l.savedOfThings() {
		out[l.StateOf(key)] = atomicfile.States{key: raw}
	}
	return out
}

func (l Layout) saveStreams(path string, states atomicfile.States) error {
	if path == l.formerState() {
		return l.writeFormerState(states)
	}
	for _, entry := range states {
		return atomicfile.WriteJSON(path, entry)
	}
	return os.Remove(path)
}

func (l Layout) readIntoLog(key string, raw json.RawMessage) (json.RawMessage, error) {
	var entry atomicfile.States
	var read formerStreamRead
	name := strings.TrimPrefix(key, streamKey)
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(entry[formerRead], &read); err != nil {
		logf("%s: only some of what it had read could be understood: %v", name, err)
	}
	_, own := builtIn(name)
	if own {
		read.Error, read.ErrorSays = "", said.Text{}
	}
	if own || l.isAThing(key) {
		if err := read.into(l.StreamLog(name)); err != nil {
			return nil, err
		}
	}
	delete(entry, formerRead)
	if len(entry) == 0 {
		return nil, nil
	}
	return json.Marshal(entry)
}

func (r formerStreamRead) into(dir string) error {
	log, err := streams.OpenLog(dir)
	if err != nil {
		logf("%s can't all be read: %v", dir, err)
	}
	now := time.Now()
	var errs []error
	for _, id := range slices.SortedFunc(maps.Keys(r.Seen), func(x, y string) int { return r.Seen[x].Compare(r.Seen[y]) }) {
		if now.Sub(r.Seen[id]) <= streams.SeenFor {
			_, err := log.New([]occurrence.Observed{{ID: id}}, log.Cursor(), r.Seen[id], streams.NotWanted)
			errs = append(errs, err)
		}
	}
	if log.Cursor() == "" {
		errs = append(errs, log.MoveTo(r.Cursor, now))
	}
	if failing := cmp.Or(r.Error, r.ErrorSays.String()); failing != "" {
		errs = append(errs, log.Failed(failing, now))
	}
	return errors.Join(errs...)
}
