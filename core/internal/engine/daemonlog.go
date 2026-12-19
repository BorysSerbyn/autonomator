package engine

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"time"
)

const (
	DaemonLogCap    = 10 << 20
	DaemonLogTail   = 1 << 20
	capRetriedAfter = 1 << 20
)

var DaemonLog = func(since time.Time) (string, error) {
	path, err := daemonLogFile()
	if err != nil || path == "" {
		return systemLog(since)
	}
	return tailOf(DaemonLogTail, path+".1", path)
}

func tailOf(most int64, paths ...string) (string, error) {
	var out []byte
	for _, path := range slices.Backward(paths) {
		b, err := tail(path, most-int64(len(out)))
		if err != nil {
			return string(out), err
		}
		out = append(b, out...)
	}
	return string(out), nil
}

func tail(path string, most int64) ([]byte, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) || most <= 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if _, err := f.Seek(max(0, info.Size()-most), io.SeekStart); err != nil {
		return nil, err
	}
	return io.ReadAll(f)
}

type cappedLog struct {
	path string
	next int64
}

func cappingDaemonLog() (stop func()) {
	path, err := daemonLogFile()
	if err != nil {
		logf("the daemon's log isn't capped: %v", err)
	}
	logging.Lock()
	capping = cappedLog{path: path, next: DaemonLogCap}
	logging.Unlock()
	return func() {
		logging.Lock()
		capping = cappedLog{}
		logging.Unlock()
	}
}

func (c *cappedLog) wrote() {
	if c.path == "" {
		return
	}
	info, err := os.Stat(c.path)
	if err != nil || info.Size() <= c.next {
		return
	}
	if err := capLog(c.path); err != nil {
		c.next = info.Size() + capRetriedAfter
		fmt.Fprintf(os.Stderr, "%s the daemon's log can't be capped: %v\n", time.Now().Format("2006-01-02 15:04:05"), err)
		return
	}
	c.next = DaemonLogCap
}

func capLog(path string) error {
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
