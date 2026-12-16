package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"time"
)

const Every = 2 * time.Second

type Change struct {
	Path string
	Kind string
}

const (
	Added   = "added"
	Changed = "changed"
	Removed = "removed"
)

type file struct {
	size int64
	mod  time.Time
}

func Print(ctx context.Context, w io.Writer, paths []string, every time.Duration) error {
	enc := json.NewEncoder(w)
	started, n := time.Now().UnixNano(), 0
	event := func(kind string, data map[string]string) error {
		n++
		return enc.Encode(line{ID: fmt.Sprintf("%d-%d", started, n), Type: kind, Data: data})
	}
	if err := event("watching", nil); err != nil {
		return err
	}
	return Poll(ctx, paths, every, func(c Change) error { return event("file."+c.Kind, map[string]string{"path": c.Path}) })
}

type line struct {
	ID   string            `json:"id"`
	Type string            `json:"type"`
	Data map[string]string `json:"data,omitempty"`
}

func Poll(ctx context.Context, paths []string, every time.Duration, changed func(Change) error) error {
	was := snapshot(paths)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		now := snapshot(paths)
		var changes []Change
		for path, f := range now {
			if old, ok := was[path]; !ok {
				changes = append(changes, Change{path, Added})
			} else if old != f {
				changes = append(changes, Change{path, Changed})
			}
		}
		for path := range was {
			if _, ok := now[path]; !ok {
				changes = append(changes, Change{path, Removed})
			}
		}
		for _, c := range changes {
			if err := changed(c); err != nil {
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
