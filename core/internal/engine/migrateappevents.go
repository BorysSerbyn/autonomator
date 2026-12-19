package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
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
	g.mu.Lock()
	g.drop("stream:" + formerAppEvents)
	g.mu.Unlock()
	return errors.Join(
		(settings.Store{Path: a.Layout.Config()}).ResetPrefix("streams."+formerAppEvents+"."),
		a.installStore().Forget(formerAppEvents),
		editJSON(a.Layout.StreamState(), []string{formerAppEvents}, func(v any) bool {
			was, _ := field(field(v, "streams"), formerAppEvents).(map[string]any)
			for _, key := range []string{"error", "errorSays", "errorAt"} {
				delete(was, key)
			}
			return was != nil
		}),
		g.save())
}
