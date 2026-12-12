package engine

import (
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func replaceAppProcesses(a *App) {
	if err := a.replaceProcesses(); err != nil {
		logf("apps: %v", err)
	}
}

func (a *App) replaceProcesses() error {
	entries, _ := os.ReadDir(a.Layout.Apps())
	var dirs []string
	for _, e := range entries {
		if dir := filepath.Join(a.Layout.Apps(), e.Name()); e.IsDir() && apps.NamesProcess(dir) {
			dirs = append(dirs, dir)
		}
	}
	if len(dirs) == 0 {
		return nil
	}
	return a.keepingUnedited(func() error {
		for _, dir := range dirs {
			former, err := apps.ReplaceProcess(dir)
			if err != nil || former == "" {
				return err
			}
			logf("apps: %s: its process is a running script now", dir)
			if err := a.carryTrust(dir, former); err != nil {
				return err
			}
		}
		return nil
	})
}

func (a *App) carryTrust(dir, former string) error {
	d, err := apps.In(a.Layout.Apps()).Read(dir)
	if err != nil {
		return err
	}
	rec, ok, err := a.trustedRecord(d.Name)
	if err != nil || !ok || rec.ExternalApp == nil {
		return err
	}
	x := ExternalAppInstallation(d)
	ap, err := x.approval(a)
	if err != nil {
		return err
	}
	was, now := rec.ExternalApp, ap.ExternalApp
	if was.Start != now.Start || was.Stop != now.Stop || was.Description != programs.ChecksumText(former) {
		return nil
	}
	return a.Trust(x)
}
