package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func streamStateInState(a *App, _ secrets.Store) error {
	path := a.Layout.StreamState()
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var old struct {
		Version int                            `json:"version"`
		Streams map[string]streams.StreamState `json:"streams"`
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
		g.changeStreamRead(name, func(s *streams.StreamState) { *s = st })
	}
	if err := g.save(); err != nil {
		return err
	}
	return os.Remove(path)
}
