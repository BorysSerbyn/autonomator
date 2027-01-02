package watch

import (
	"context"
	"io/fs"
	"path/filepath"
	"time"
)

var Every = 2 * time.Second

type Changed struct{ Paths []string }

type file struct {
	size int64
	mod  time.Time
}

func Files(ctx context.Context, paths func() []string, every time.Duration, tell func(Changed)) error {
	was := snapshot(paths())
	tell(Changed{})
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		now := snapshot(paths())
		var differ []string
		for path, f := range now {
			if old, ok := was[path]; !ok || old != f {
				differ = append(differ, path)
			}
		}
		for path := range was {
			if _, ok := now[path]; !ok {
				differ = append(differ, path)
			}
		}
		if len(differ) > 0 {
			tell(Changed{differ})
		}
		was = now
	}
}

func snapshot(paths []string) map[string]file {
	out := map[string]file{}
	for _, root := range paths {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if info, err := d.Info(); err == nil {
				out[path] = file{info.Size(), info.ModTime()}
			}
			return nil
		})
	}
	return out
}
