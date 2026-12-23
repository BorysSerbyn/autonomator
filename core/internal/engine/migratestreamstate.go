package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func streamStateInState(a *App, _ secrets.Store) error {
	path := a.Layout.StreamState()
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if a.graph != nil {
		return leftAsIs(errWaitsForStart)
	}
	var old struct {
		Version int                        `json:"version"`
		Streams map[string]json.RawMessage `json:"streams"`
	}
	if err == nil {
		err = json.Unmarshal(raw, &old)
	}
	if err == nil && old.Version != 1 {
		err = fmt.Errorf("unknown state version %d", old.Version)
	}
	states, unread := atomicfile.ReadStates(a.Layout.State())
	if err = errors.Join(err, unread); err != nil {
		return leftAsIs(fmt.Errorf("%s: %w", path, err))
	}
	for name, st := range old.Streams {
		entry := atomicfile.States{}
		if raw := states[streamKey+name]; len(raw) > 0 {
			if err := json.Unmarshal(raw, &entry); err != nil {
				return leftAsIs(fmt.Errorf("%s: the stream %s: %w", path, name, err))
			}
		}
		if _, has := entry[formerRead]; has {
			continue
		}
		entry[formerRead] = st
		if states[streamKey+name], err = json.Marshal(entry); err != nil {
			return err
		}
	}
	if err := atomicfile.Save(a.Layout.State(), states); err != nil {
		return err
	}
	return os.Remove(path)
}
