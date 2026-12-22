package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type formerSeen struct {
	Read struct {
		Seen map[string]time.Time `json:"seen"`
	} `json:"read"`
}

func seenInAnArchive(a *App, _ secrets.Store) error {
	if !a.savedSays(`"seen"`) {
		return nil
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("the events each stream has seen, out of state.json: %w", err))
	}
	g.mu.Lock()
	held := map[string]map[string]time.Time{}
	for _, entries := range []atomicfile.States{g.saved, g.things} {
		for key, raw := range entries {
			var v formerSeen
			if name, ok := strings.CutPrefix(key, streamKey); ok && json.Unmarshal(raw, &v) == nil && len(v.Read.Seen) > 0 {
				held[name] = v.Read.Seen
			}
		}
	}
	g.mu.Unlock()
	var left []error
	for _, name := range slices.Sorted(maps.Keys(held)) {
		if err := g.archiveSeen(name, held[name]); err != nil {
			left = append(left, leftAsIs(fmt.Errorf("the events the stream %s has seen: %w", name, err)))
		}
	}
	return errors.Join(append(left, g.save())...)
}

func (g *graph) archiveSeen(name string, seen map[string]time.Time) error {
	archive := g.seenBy(name)
	if archive == (streams.Seen{}) {
		var err error
		if archive, err = streams.OpenSeen(g.app.Layout.Seen(name)); err != nil {
			return err
		}
	}
	ids := slices.SortedFunc(maps.Keys(seen), func(x, y string) int { return seen[x].Compare(seen[y]) })
	var errs []error
	for _, id := range ids {
		if time.Since(seen[id]) <= streams.SeenFor {
			_, err := archive.New([]occurrence.Observed{{ID: id}}, seen[id])
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return g.edit(streamKey+name, func(raw json.RawMessage) (json.RawMessage, error) {
		var v map[string]json.RawMessage
		if err := json.Unmarshal(raw, &v); err != nil || len(v["read"]) == 0 {
			return raw, err
		}
		var read map[string]json.RawMessage
		if err := json.Unmarshal(v["read"], &read); err != nil {
			return nil, err
		}
		delete(read, "seen")
		b, err := json.Marshal(read)
		if err != nil {
			return nil, err
		}
		v["read"] = b
		return json.Marshal(v)
	})
}
