package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type Plan struct {
	Session     *PlanWindow   `json:"session,omitempty"`
	Weekly      *PlanWindow   `json:"weekly,omitempty"`
	Models      []ModelWindow `json:"models,omitempty"`
	FetchedAt   *time.Time    `json:"fetchedAt,omitempty"`
	TriedAt     *time.Time    `json:"triedAt,omitempty"`
	TryError    string        `json:"tryError,omitempty"`
	TryFailures int           `json:"tryFailures,omitempty"`
	Unreadable  bool          `json:"unreadable,omitempty"`
	RecordedAt  *time.Time    `json:"recordedAt,omitempty"`
}

type PlanWindow struct {
	UsedPercent float64   `json:"usedPercent"`
	ResetsAt    time.Time `json:"resetsAt"`
}

type ModelWindow struct {
	Model string `json:"model"`
	PlanWindow
}

type Limit struct {
	Kind     string
	Model    string
	Percent  float64
	ResetsAt time.Time
}

type Unreadable string

func (e Unreadable) Error() string { return string(e) }

const failuresUnreadable = 3

func (p *Plan) CantRead() bool {
	return p.TryError != "" && (p.Unreadable || p.TryFailures >= failuresUnreadable)
}

const limitHitRetry = time.Hour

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

func AssessPlan(p *Plan, limitPercent float64, now time.Time) Report {
	r := Report{Kind: KindPlan, Fix: "wait for the plan's usage to reset, or raise llm.usage-limit", LimitPercent: limitPercent, FetchedAt: p.FetchedAt, ReadError: p.TryError, RecordedAt: p.RecordedAt,
		Title: fmt.Sprintf("Limit: %g%% of the plan", limitPercent)}
	for _, w := range []struct {
		name, length, words string
		known               *PlanWindow
	}{{"session", "5h", "5-hour", p.Session}, {"weekly", "7d", "weekly", p.Weekly}} {
		win := Window{Name: w.name, Length: w.length, Label: words.Capitalize(w.name) + " (" + w.length + ")", Text: "Not known"}
		if k := w.known; k != nil {
			used, resets := k.UsedPercent, k.ResetsAt
			if !resets.After(now) {
				used = 0
			}
			win.UsedPercent, win.ResetsAt = &used, &resets
			win.Text, win.Caption = fmt.Sprintf("%.0f%% used", used), "Resets "+words.When(resets, now)+"."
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
		r.Notes = append(r.Notes, fmt.Sprintf("%s weekly: %.0f%% used, resets %s", m.Model, used, words.When(resets, now)))
	}
	if len(p.Models) > 0 {
		r.Notes = append(r.Notes, "Single-model limits are shown only; runs don't stop on them.")
	}
	switch latest := latestOf(r.FetchedAt, r.RecordedAt); {
	case latest != nil:
		r.Notes = append(r.Notes, "As of "+words.When(*latest, now)+".")
	case p.Session == nil && p.Weekly == nil:
		r.Windows = []Window{}
		r.Notes = append(r.Notes, "Not read yet.")
	}
	if r.ReadError != "" {
		r.Notes = append(r.Notes, "Couldn't read usage just now: "+r.ReadError)
	}
	return r
}

func latestOf(times ...*time.Time) *time.Time {
	var latest *time.Time
	for _, t := range times {
		if t != nil && (latest == nil || t.After(*latest)) {
			latest = t
		}
	}
	return latest
}
