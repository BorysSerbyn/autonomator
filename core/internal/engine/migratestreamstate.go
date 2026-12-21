package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func streamStateInState(a *App, _ secrets.Store) error {
	path := a.Layout.StreamState()
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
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
	if err != nil {
		return leftAsIs(fmt.Errorf("%s: %w", path, err))
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("%s: %w", path, err))
	}
	for name, st := range old.Streams {
		if err := g.edit(streamKey+name, func(raw json.RawMessage) (json.RawMessage, error) {
			var v map[string]json.RawMessage
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &v); err != nil {
					return nil, err
				}
			}
			if v == nil {
				v = map[string]json.RawMessage{}
			}
			v["read"] = st
			return json.Marshal(v)
		}); err != nil {
			return leftAsIs(fmt.Errorf("%s: the stream %s: %w", path, name, err))
		}
	}
	if err := g.save(); err != nil {
		return err
	}
	return os.Remove(path)
}
