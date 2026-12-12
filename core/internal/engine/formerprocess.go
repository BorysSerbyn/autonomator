package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func (a *App) replaceAppProcesses() error {
	var errs []error
	entries, _ := os.ReadDir(a.Layout.Apps())
	for _, e := range entries {
		dir := filepath.Join(a.Layout.Apps(), e.Name())
		if !e.IsDir() || !apps.NamesProcess(dir) {
			continue
		}
		err := a.keepingUnedited(func() error {
			former, err := apps.ReplaceProcess(dir)
			if err != nil || former == "" {
				return err
			}
			logf("apps: %s: its process is a running script now", dir)
			return a.carryTrust(e.Name(), former)
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", dir, err))
		}
	}
	return errors.Join(errs...)
}

func (a *App) carryTrust(name, former string) error {
	d, err := a.FindExternalApp(name)
	if err != nil {
		return err
	}
	rec, ok, err := a.trustedRecord(name)
	if err != nil || !ok || rec.ExternalApp == nil {
		return err
	}
	ap, err := ExternalAppInstallation(d).approval(a)
	if err != nil {
		return err
	}
	was, now := rec.ExternalApp, ap.ExternalApp
	if was.Start != now.Start || was.Stop != now.Stop || was.Description != programs.ChecksumText(former) {
		return nil
	}
	return a.trustStore().Trust(map[string]trust.Approval{name: ap}, time.Now())
}
