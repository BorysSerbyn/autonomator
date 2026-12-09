package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

// Plan is what's known of the Claude plan's usage (plan-usage.json): the
// last reading of Claude Code's /usage, and limits runs hit since. The app
// never works out a cost for this backend.
type Plan struct {
	Session *PlanWindow `json:"session,omitempty"` // the 5-hour limit
	Weekly  *PlanWindow `json:"weekly,omitempty"`  // the weekly limit, all models
	// Models are the weekly limits of single models (shown, never applied).
	Models []ModelWindow `json:"models,omitempty"`
	// FetchedAt is when /usage last answered; TriedAt when it was last asked
	// (so a failing /usage isn't asked again at once), and TryError why it
	// last failed ("" when it answered).
	FetchedAt *time.Time `json:"fetchedAt,omitempty"`
	TriedAt   *time.Time `json:"triedAt,omitempty"`
	TryError  string     `json:"tryError,omitempty"`
	// TryFailures counts the tries in a row that failed, and Unreadable says
	// the last one answered without a report the app can read (an Unreadable
	// error): see CantRead.
	TryFailures int  `json:"tryFailures,omitempty"`
	Unreadable  bool `json:"unreadable,omitempty"`
	// RecordedAt is when Claude Code's status line last recorded it (the
	// fallback while /usage can't be read).
	RecordedAt *time.Time `json:"recordedAt,omitempty"`
}

// PlanWindow is one of the plan's limits.
type PlanWindow struct {
	UsedPercent float64   `json:"usedPercent"`
	ResetsAt    time.Time `json:"resetsAt"`
}

// ModelWindow is one model's weekly limit.
type ModelWindow struct {
	Model string `json:"model"`
	PlanWindow
}

// Limit is one of the plan's limits as Claude Code's /usage reports it.
type Limit struct {
	// Kind is "session", "weekly_all" or "weekly_scoped" (one model: Model).
	Kind     string
	Model    string
	Percent  float64
	ResetsAt time.Time
}

// Unreadable is a /usage failure that trying again won't fix: Claude Code
// answered, without a usage report the app can read.
type Unreadable string

func (e Unreadable) Error() string { return string(e) }

// failuresUnreadable is how many tries in a row must fail before /usage
// counts as unreadable when it didn't answer at all: one try can fail (a slow
// start, a busy machine, its rate limit) and the next one work.
const failuresUnreadable = 3

// CantRead says /usage can't be read: it answered without a report the app
// can read, or failuresUnreadable tries in a row failed. A reading since
// clears it.
func (p *Plan) CantRead() bool {
	return p.TryError != "" && (p.Unreadable || p.TryFailures >= failuresUnreadable)
}

// limitHitRetry is when to try again after a run hit a limit without saying
// when it resets.
const limitHitRetry = time.Hour

// LoadPlan reads the plan file; none yet is an empty plan.
func LoadPlan(path string) (*Plan, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &Plan{}, nil
	}
	if err != nil {
		return nil, err
	}
	var p Plan
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &p, nil
}

// Refresh reads the plan's usage again with fetch when the last reading is
// older than maxAge (or there's none), and returns what's known. A fetch
// that fails keeps the last reading, and isn't retried before maxAge either.
// Concurrent processes share one fetch (the file's lock).
func Refresh(path string, maxAge time.Duration, now time.Time, fetch func() ([]Limit, error)) (*Plan, error) {
	var plan *Plan
	err := atomicfile.UpdateJSON(path, LoadPlan, func(p *Plan) error {
		plan = p
		last := p.TriedAt
		if last != nil && now.Sub(*last) < maxAge {
			return nil
		}
		p.TriedAt = &now
		limits, err := fetch()
		if err != nil {
			var unreadable Unreadable
			p.TryError, p.TryFailures, p.Unreadable = err.Error(), p.TryFailures+1, errors.As(err, &unreadable)
			return nil
		}
		p.FetchedAt, p.TryError, p.TryFailures, p.Unreadable = &now, "", 0, false
		p.Session, p.Weekly, p.Models = nil, nil, nil
		for _, l := range limits {
			w := PlanWindow{UsedPercent: l.Percent, ResetsAt: l.ResetsAt}
			switch l.Kind {
			case "session":
				p.Session = &w
			case "weekly_all":
				p.Weekly = &w
			case "weekly_scoped":
				p.Models = append(p.Models, ModelWindow{Model: l.Model, PlanWindow: w})
			}
		}
		return nil
	})
	return plan, err
}

// RecordStatusLine records the plan's windows as Claude Code's status line
// gave them (session: the 5-hour one); nil ones are left as they were.
func RecordStatusLine(path string, session, weekly *PlanWindow, now time.Time) error {
	if session == nil && weekly == nil {
		return nil
	}
	return atomicfile.UpdateJSON(path, LoadPlan, func(p *Plan) error {
		if session != nil {
			p.Session = session
		}
		if weekly != nil {
			p.Weekly = weekly
		}
		p.RecordedAt = &now
		return nil
	})
}

// RecordLimitHit records that a run hit the plan's session or weekly limit:
// it's used up until resetsAt (zero: unknown, so it's tried again in an hour).
func RecordLimitHit(path, window string, resetsAt, now time.Time) error {
	if resetsAt.IsZero() {
		resetsAt = now.Add(limitHitRetry)
	}
	w := &PlanWindow{UsedPercent: 100, ResetsAt: resetsAt}
	return atomicfile.UpdateJSON(path, LoadPlan, func(p *Plan) error {
		if window == "weekly" {
			p.Weekly = w
		} else {
			p.Session = w
		}
		return nil
	})
}

// AssessPlan is the plan's usage against llm.usage-limit at now: the
// session and all-models weekly limits apply. A window whose reset has
// passed is back at 0%. Nothing known is never over: runs go ahead.
func AssessPlan(p *Plan, limitPercent float64, now time.Time) Report {
	r := Report{Kind: KindPlan, LimitPercent: limitPercent, FetchedAt: p.FetchedAt, ReadError: p.TryError, RecordedAt: p.RecordedAt}
	for _, w := range []struct {
		name, length, words string
		known               *PlanWindow
	}{{"session", "5h", "5-hour", p.Session}, {"weekly", "7d", "weekly", p.Weekly}} {
		win := Window{Name: w.name, Length: w.length}
		if k := w.known; k != nil {
			used, resets := k.UsedPercent, k.ResetsAt
			if !resets.After(now) {
				used = 0 // reset since the reading
			}
			win.UsedPercent, win.ResetsAt = &used, &resets
			win.Over = used >= 100 || used > limitPercent
			if win.Over && !r.Over {
				r.Over = true
				r.Reason = fmt.Sprintf("the Claude plan's %s usage is at %.0f%%, past llm.usage-limit (%g%%); it resets %s",
					w.words, used, limitPercent, resets.Local().Format("Mon 15:04"))
				if used >= 100 {
					r.Reason = fmt.Sprintf("the Claude plan's %s limit is reached; it resets %s", w.words, resets.Local().Format("Mon 15:04"))
				}
			}
		}
		r.Windows = append(r.Windows, win)
	}
	for _, m := range p.Models {
		used, resets := m.UsedPercent, m.ResetsAt
		if !resets.After(now) {
			used = 0
		}
		r.Models = append(r.Models, ModelUsage{Model: m.Model, UsedPercent: used, ResetsAt: resets})
	}
	return r
}
