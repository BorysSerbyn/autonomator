package update

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
)

type Progress struct {
	Tag        string     `json:"tag,omitempty"`
	Step       string     `json:"step,omitempty"`
	Detail     string     `json:"detail,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Error      string     `json:"error,omitempty"`
	Detached   bool       `json:"detached,omitempty"`
	Automatic  bool       `json:"automatic,omitempty"`
}

func (p Progress) Installed() bool { return p.FinishedAt != nil && p.Error == "" && p.Tag != "" }

func ReadProgress(path string) (p Progress, ok bool, err error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Progress{}, false, nil
	}
	if err != nil {
		return Progress{}, false, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return Progress{}, false, err
	}
	return p, true, nil
}

const (
	StateNone       = "none"
	StateInstalling = "installing"
	StateDone       = "done"
	StateFailed     = "failed"
)

const startGrace = 30 * time.Second

func Installing(lockPath string) bool {
	unlock, err := filelock.Lock(lockPath, false)
	if err != nil {
		return errors.Is(err, filelock.ErrHeld)
	}
	unlock()
	return false
}

type Attempt struct {
	Progress Progress
	Recorded bool
	Held     bool
	Log      string
}

func ReadAttempt(progressPath, lockPath, logPath string) (Attempt, error) {
	p, ok, err := ReadProgress(progressPath)
	if err != nil {
		return Attempt{}, err
	}
	return Attempt{Progress: p, Recorded: ok, Held: Installing(lockPath), Log: logPath}, nil
}

func (a Attempt) At(now time.Time) (state string, p Progress) {
	p = a.Progress
	switch {
	case !a.Recorded && a.Held:
		return StateInstalling, p
	case !a.Recorded:
		return StateNone, p
	case p.FinishedAt != nil && p.Error != "":
		return StateFailed, p
	case p.FinishedAt != nil:
		return StateDone, p
	case a.Held || now.Sub(p.UpdatedAt) < startGrace:
		return StateInstalling, p
	}
	p.Error = "it stopped before it finished (log: " + a.Log + ")"
	return StateFailed, p
}

func (a Attempt) Failed(now time.Time) (tag, why string, at time.Time) {
	state, p := a.At(now)
	if state != StateFailed {
		return "", "", time.Time{}
	}
	return p.Tag, p.Error, *cmp.Or(p.FinishedAt, &p.UpdatedAt)
}

const detailEvery = time.Second

const maxDetail = 200

type Reporter struct {
	path    string
	mu      sync.Mutex
	p       Progress
	partial []byte
	written time.Time
	now     func() time.Time
}

func NewReporter(path, step string) *Reporter {
	r := &Reporter{path: path, now: time.Now}
	now := r.now()
	r.p = Progress{Step: step, StartedAt: now, UpdatedAt: now}
	r.save()
	return r
}

func (r *Reporter) Detached(automatic bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.p.Detached, r.p.Automatic = true, automatic
	r.save()
}

func (r *Reporter) Tag(tag string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.p.Tag = tag
	r.save()
}

func (r *Reporter) Step(step string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.p.Step, r.p.Detail, r.partial = step, "", nil
	r.save()
}

func (r *Reporter) Finish(step string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	r.p.FinishedAt = &now
	if err != nil {
		r.p.Error = err.Error()
	} else {
		r.p.Step, r.p.Detail = step, ""
	}
	r.save()
}

func (r *Reporter) Write(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.partial = append(r.partial, b...)
	text := strings.ReplaceAll(string(r.partial), "\r", "\n")
	lines := strings.Split(text, "\n")
	r.partial = []byte(lines[len(lines)-1])
	for i := len(lines) - 2; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			if runes := []rune(line); len(runes) > maxDetail {
				line = string(runes[:maxDetail]) + "…"
			}
			r.p.Detail = line
			break
		}
	}
	if r.now().Sub(r.written) >= detailEvery {
		r.save()
	}
	return len(b), nil
}

func (r *Reporter) save() {
	if r.path == "" {
		return
	}
	r.p.UpdatedAt = r.now()
	r.written = r.p.UpdatedAt
	_ = atomicfile.WriteJSON(r.path, r.p)
}
