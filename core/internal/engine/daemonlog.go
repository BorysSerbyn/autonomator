package engine

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"
)

const (
	DaemonLogCap  = 10 << 20
	DaemonLogTail = 1 << 20
)

var DaemonLog = func(since time.Time) (string, error) {
	path, err := daemonLogFile()
	if err != nil || path == "" {
		return systemLog(since)
	}
	return tailOf(path, DaemonLogTail)
}

func tailOf(path string, most int64) (string, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if _, err := f.Seek(max(0, info.Size()-most), io.SeekStart); err != nil {
		return "", err
	}
	b, err := io.ReadAll(f)
	return string(b), err
}

func capDaemonLog(context.Context, *App) error {
	path, err := daemonLogFile()
	if err != nil || path == "" {
		return err
	}
	return capLog(path, DaemonLogCap)
}

func capLog(path string, most int64) error {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && info.Size() <= most {
		return nil
	}
	if err != nil {
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".1", b, 0o600); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return f.Truncate(0)
}
