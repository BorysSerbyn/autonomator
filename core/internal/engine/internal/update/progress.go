package update

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Progress struct {
	Tag        string     `json:"tag,omitempty"`
	Step       string     `json:"step,omitempty"`
	StepSays   said.Text  `json:"stepSays,omitzero"`
	Detail     string     `json:"detail,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Error      string     `json:"error,omitempty"`
	ErrorSays  said.Text  `json:"errorSays,omitzero"`
}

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

func Latest(progressPath, lockPath, logPath string, now time.Time) (state string, p Progress, err error) {
	p, ok, err := ReadProgress(progressPath)
	if err != nil {
		return StateNone, Progress{}, err
	}
	held := Installing(lockPath)
	switch {
	case !ok && held:
		return StateInstalling, p, nil
	case !ok:
		return StateNone, p, nil
	case held || (p.FinishedAt == nil && now.Sub(p.UpdatedAt) < startGrace):
		p.FinishedAt, p.Error, p.ErrorSays = nil, "", said.Text{}
		return StateInstalling, p, nil
	case p.FinishedAt == nil:
		p.Error, p.ErrorSays = "", said.So("update-stopped", logPath)
		return StateFailed, p, nil
	case p.Error != "" || !p.ErrorSays.IsZero():
		return StateFailed, p, nil
	}
	return StateDone, p, nil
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

func NewReporter(path string, step said.Text) *Reporter {
	r := &Reporter{path: path, now: time.Now}
	now := r.now()
	r.p = Progress{StepSays: step, StartedAt: now, UpdatedAt: now}
	r.save()
	return r
}

func (r *Reporter) Tag(tag string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.p.Tag = tag
	r.save()
}

func (r *Reporter) Step(step said.Text) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.p.StepSays, r.p.Detail, r.partial = step, "", nil
	r.save()
}

func (r *Reporter) Finish(step said.Text, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	r.p.FinishedAt = &now
	if err != nil {
		r.p.ErrorSays = said.TextOf(err)
	} else {
		r.p.StepSays, r.p.Detail = step, ""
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
