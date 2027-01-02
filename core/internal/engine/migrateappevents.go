package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const (
	formerAppEvents       = "app-events"
	formerAppEventsScript = "#!/bin/sh\nexec \"$PA_APP\" --config \"$PA_CONFIG\" events\n"
)

func appEventsBuiltIn(a *App, _ secrets.Store) error {
	dir := filepath.Join(a.Layout.Streams(), formerAppEvents)
	if raw, err := os.ReadFile(filepath.Join(dir, "events")); err != nil || string(raw) != formerAppEventsScript {
		return nil
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("the stream %s: %w", formerAppEvents, err))
	}
	if err := os.RemoveAll(dir); err != nil {
		return leftAsIs(err)
	}
	return errors.Join(g.hasWrittenFiles(),
		g.changesSaved(func(_ state.Write, is atomicfile.States) error { delete(is, streamKey+formerAppEvents); return nil }),
		dropSettings(a.Layout.Config(), func(key string) bool { return strings.HasPrefix(key, "streams."+formerAppEvents+".") }),
		g.save())
}
