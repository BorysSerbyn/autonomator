package engine

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func remoteStreamCopies(a *App, _ secrets.Store) error {
	dir := filepath.Dir(a.Layout.formerRemoteNotifications("x"))
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		switch {
		case strings.HasSuffix(e.Name(), ".shown.json"), strings.HasSuffix(e.Name(), ".shown.json.lock"):
		case strings.HasSuffix(e.Name(), ".notifications.json") && windowed(path):
		default:
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func windowed(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var w struct {
		Count *int `json:"count"`
	}
	return json.Unmarshal(b, &w) == nil && w.Count != nil
}
