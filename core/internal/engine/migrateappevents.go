package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

const formerAppEvents = "app-events"

var formerAppEventsFiles = map[string]string{
	"stream.yaml": "description: The app's notifications and health changes\nexecutable: ./events\nmode: live\nevents:\n" +
		"  notification: the app notifies\n  status: the app's health changes\n",
	"events": "#!/bin/sh\nexec \"$PA_APP\" --config \"$PA_CONFIG\" events\n",
}

func appEventsBuiltIn(a *App, _ secrets.Store) error {
	dir := filepath.Join(a.Layout.Streams(), formerAppEvents)
	if !shippedAppEvents(dir) {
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
		g.save())
}

func shippedAppEvents(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	seen := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if want, ok := formerAppEventsFiles[e.Name()]; !ok || err != nil || string(raw) != want {
			return false
		}
		seen++
	}
	return seen == len(formerAppEventsFiles)
}
