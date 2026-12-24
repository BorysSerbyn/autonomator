package watch

import (
	"context"
	"io"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

var Every = 2 * time.Second

type file struct {
	size int64
	mod  time.Time
}

func Print(ctx context.Context, w io.Writer, paths []string, every time.Duration) error {
	events, was := streams.NewEmitter(w), snapshot(paths)
	if err := events.Emit("watching", nil); err != nil {
		return err
	}
	return poll(ctx, paths, was, every, func(changed []string) error {
		return events.Emit("files.changed", map[string][]string{"paths": changed})
	})
}

func Poll(ctx context.Context, paths []string, every time.Duration, changed func(paths []string) error) error {
	return poll(ctx, paths, snapshot(paths), every, changed)
}

func poll(ctx context.Context, paths []string, was map[string]file, every time.Duration, changed func(paths []string) error) error {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		now := snapshot(paths)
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
			if err := changed(differ); err != nil {
				return err
			}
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
