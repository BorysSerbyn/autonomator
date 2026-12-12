package apps

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
)

var ErrInUse = errors.New("a run that needs it running is using it")

type Holds struct{ dir string }

func HoldsDir(locks string) string { return filepath.Join(locks, "apps") }

func HoldsOf(locks, name string) Holds { return Holds{filepath.Join(HoldsDir(locks), name)} }

func ClosedApps(locks string) []string {
	entries, _ := os.ReadDir(HoldsDir(locks))
	var out []string
	for _, e := range entries {
		if _, err := os.Stat(HoldsOf(locks, e.Name()).record()); err == nil {
			out = append(out, e.Name())
		}
	}
	return out
}

func (h Holds) Guard(wait bool) (func(), error) {
	return filelock.Lock(filepath.Join(h.dir, "guard.lock"), wait)
}

func (h Holds) Use() (*os.File, func(), error) {
	f, err := filelock.Take(h.inUse(), true)
	if err != nil {
		return nil, nil, err
	}
	return f, func() { filelock.Drop(f) }, nil
}

func (h Holds) Hold(by string) (*os.File, func(), error) {
	in, err := filelock.Take(h.inUse(), false)
	if errors.Is(err, filelock.ErrHeld) {
		return nil, nil, ErrInUse
	}
	if err != nil {
		return nil, nil, err
	}
	filelock.Drop(in)
	path := h.holder(by)
	f, err := filelock.Take(path, false)
	if err != nil {
		return nil, nil, err
	}
	return f, func() {
		filelock.Drop(f)
		_ = os.Remove(path)
	}, nil
}

func (h Holds) Holders() []string {
	entries, _ := os.ReadDir(filepath.Join(h.dir, "holders"))
	var out []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".lock")
		if !ok {
			continue
		}
		f, err := filelock.Take(h.holder(name), true)
		if errors.Is(err, filelock.ErrHeld) {
			out = append(out, name)
		} else if err == nil {
			filelock.Drop(f)
		}
	}
	return out
}

func (h Holds) Record() (wasRunning, closed bool) {
	b, err := os.ReadFile(h.record())
	if err != nil {
		return false, false
	}
	return string(b) == wasRunningText, true
}

const wasRunningText = "was running"

func (h Holds) WriteRecord(wasRunning bool) error {
	text := "wasn't running"
	if wasRunning {
		text = wasRunningText
	}
	return os.WriteFile(h.record(), []byte(text), 0o600)
}

func (h Holds) ClearRecord() error {
	var errs []error
	for _, path := range []string{h.reopenFailure(), h.record()} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (h Holds) ReopenFailure() (why string, at time.Time, failed bool) {
	info, err := os.Stat(h.reopenFailure())
	if _, closed := h.Record(); err != nil || !closed {
		return "", time.Time{}, false
	}
	b, _ := os.ReadFile(h.reopenFailure())
	return string(b), info.ModTime(), true
}

func (h Holds) WriteReopenFailure(why string) (first bool, err error) {
	_, _, failed := h.ReopenFailure()
	if err := os.WriteFile(h.reopenFailure(), []byte(why), 0o600); err != nil {
		return false, err
	}
	return !failed, nil
}

func (h Holds) inUse() string           { return filepath.Join(h.dir, "in-use.lock") }
func (h Holds) holder(by string) string { return filepath.Join(h.dir, "holders", by+".lock") }
func (h Holds) record() string          { return filepath.Join(h.dir, "closed") }
func (h Holds) reopenFailure() string   { return filepath.Join(h.dir, "reopen-failed") }
