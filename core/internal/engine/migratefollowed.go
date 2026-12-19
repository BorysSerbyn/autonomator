package engine

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const followedAppKey = "core"

func remotesFollowedOnly(a *App, _ secrets.Store) error {
	caches, _ := filepath.Glob(filepath.Join(a.Layout.in("remotes"), "*.json"))
	var errs []error
	for _, path := range caches {
		if strings.HasSuffix(path, ".notifications.json") {
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(append(errs, ownNotificationsOnly(a.Layout.State()))...)
}

func ownNotificationsOnly(path string) error {
	states, err := atomicfile.ReadStates(path)
	if err != nil || states[followedAppKey] == nil {
		return err
	}
	var app struct {
		Notifications map[string]json.RawMessage `json:"notifications"`
	}
	if json.Unmarshal(states[followedAppKey], &app) != nil || app.Notifications == nil || strings.HasPrefix(string(app.Notifications["notifications"]), "[") {
		return nil
	}
	own, err := json.Marshal(map[string]json.RawMessage{"notifications": app.Notifications[""]})
	if err != nil {
		return err
	}
	if app.Notifications[""] == nil {
		delete(states, followedAppKey)
	} else {
		states[followedAppKey] = own
	}
	return atomicfile.Save(path, states)
}
