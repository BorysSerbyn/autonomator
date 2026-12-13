package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

var processLine = regexp.MustCompile(`(?m)^process:.*$`)

func runningScripts(a *App, _ secrets.Store) error {
	var errs []error
	for _, dir := range folders(a.Layout.Apps()) {
		if err := runningScript(a, dir); err != nil {
			errs = append(errs, leftAsIs(fmt.Errorf("%s: %w", dir, err)))
		}
	}
	return errors.Join(errs...)
}

func runningScript(a *App, dir string) error {
	desc := filepath.Join(dir, apps.DescriptionFile)
	raw, err := os.ReadFile(desc)
	if err != nil {
		return nil
	}
	var f struct{ Process, Running string }
	if yaml.Unmarshal(raw, &f) != nil || f.Process == "" || f.Running != "" {
		return nil
	}
	script, body := processCheck(f.Process)
	path := filepath.Join(dir, script)
	if had, err := os.ReadFile(path); err == nil && string(had) != body || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("its process can't become a running script: %s is taken", path)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		return err
	}
	to := processLine.ReplaceAll(raw, []byte("running: ./"+script))
	sum, err := programs.Checksum(path)
	if err != nil {
		return err
	}
	return a.rewrite(filepath.Base(dir), desc, raw, to, func(ap *trust.Approval) {
		if ap.ExternalApp != nil && ap.ExternalApp.Running == "" {
			ap.ExternalApp.Running = sum
		}
	})
}
