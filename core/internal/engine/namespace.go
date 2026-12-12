package engine

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
)

func (a *App) migrateNamespace() error {
	rewrites := map[string]string{}
	for _, dir := range []string{a.Layout.Routines(), a.Layout.Hooks()} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(path) != routines.Ext {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if out, changed := routines.Renamespaced(string(src)); changed {
				rewrites[path] = out
			}
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if len(rewrites) == 0 {
		return nil
	}
	return a.keepingUnedited(func() error {
		for path, out := range rewrites {
			if err := atomicfile.Write(path, []byte(out)); err != nil {
				return err
			}
			logf("%s: its keys are %s.* now", path, routines.Namespace)
		}
		return nil
	})
}

func (a *App) keepingUnedited(change func() error) error {
	f, err := a.installStore().Load()
	if err != nil {
		return err
	}
	unedited := map[string]installs.Record{}
	for name, rec := range f.Installs {
		if h, err := a.installedHash(rec.Kind, name); err == nil && h == rec.Installed {
			unedited[name] = rec
		}
	}
	if err := change(); err != nil {
		return err
	}
	return a.installStore().Change(func(f *installs.File) error {
		for name, rec := range unedited {
			if h, err := a.installedHash(rec.Kind, name); err == nil {
				rec.Installed = h
				f.Installs[name] = rec
			}
		}
		return nil
	})
}
