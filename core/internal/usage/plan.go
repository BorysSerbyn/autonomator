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
	Windows
	Models      []ModelWindow
	FetchedAt   *time.Time
	triedAt     time.Time
	tryError    string
	tryFailures int
	unreadable  bool
}

type Windows struct {
	Session *PlanWindow `json:"session,omitempty"`
	Weekly  *PlanWindow `json:"weekly,omitempty"`
}

type PlanWindow struct {
	UsedPercent float64   `json:"usedPercent"`
	ResetsAt    time.Time `json:"resetsAt"`
	KnownAt     time.Time `json:"knownAt"`
}

func (w *PlanWindow) orLater(as *PlanWindow) *PlanWindow {
	if w == nil || as != nil && as.KnownAt.After(w.KnownAt) {
		return as
	}
	return w
}

func (w Windows) OrLater(as Windows) Windows {
	return Windows{w.Session.orLater(as.Session), w.Weekly.orLater(as.Weekly)}
}

func (w Windows) Latest() (at time.Time) {
	if latest := w.knownAt(); latest != nil {
		at = *latest
	}
	return at
}

func (w Windows) knownAt() *time.Time {
	if latest := w.Session.orLater(w.Weekly); latest != nil {
		return &latest.KnownAt
	}
	return nil
}

func (w Windows) at(now time.Time) Windows {
	for _, is := range []**PlanWindow{&w.Session, &w.Weekly} {
		if *is != nil {
			*is = &PlanWindow{(*is).UsedPercent, (*is).ResetsAt, now}
		}
	}
	return w
}

type ModelWindow struct {
	Model string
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

func (p Plan) CantRead() bool {
	return p.tryError != "" && (p.unreadable || p.tryFailures >= failuresUnreadable)
}

func (p Plan) refreshed(maxAge time.Duration, now time.Time, fetch func() ([]Limit, error)) Plan {
	if !p.triedAt.IsZero() && now.Sub(p.triedAt) < maxAge {
		return p
	}
	limits, err := fetch()
	if err != nil {
		var unreadable Unreadable
		p.triedAt, p.tryError, p.tryFailures, p.unreadable = now, words.Clip(err.Error(), words.LineCap), p.tryFailures+1, errors.As(err, &unreadable)
		return p
	}
	is := Plan{FetchedAt: &now, triedAt: now}
	for _, l := range limits {
		w := PlanWindow{UsedPercent: l.Percent, ResetsAt: l.ResetsAt, KnownAt: now}
		switch l.Kind {
		case "session":
			is.Session = &w
		case "weekly_all":
			is.Weekly = &w
		case "weekly_scoped":
			is.Models = append(is.Models, ModelWindow{Model: l.Model, PlanWindow: w})
		}
	}
	return is
}

func StatusLineSaw(path string) (w Windows, err error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return w, nil
	}
	if err != nil {
		return w, err
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return Windows{}, fmt.Errorf("%s: %w", path, err)
	}
	return w, nil
}

func RecordStatusLine(path string, sees Windows, now time.Time) error {
	if sees == (Windows{}) {
		return nil
	}
	was, _ := StatusLineSaw(path)
	return atomicfile.WriteJSON(path, was.OrLater(sees.at(now)))
}

type LimitHit struct {
	Window   string     `json:"window" jsonschema:"enum=session,enum=weekly" desc:"Window is which of the plan's limits it is: the 5-hour one (session) or the weekly one."`
	ResetsAt *time.Time `json:"resetsAt,omitempty" desc:"ResetsAt is when it resets, if Claude Code said."`
}

const limitHitRetry = time.Hour

func (h *LimitHit) Windows(at time.Time) Windows {
	w := &PlanWindow{UsedPercent: 100, ResetsAt: at.Add(limitHitRetry), KnownAt: at}
	if h.ResetsAt != nil {
		w.ResetsAt = *h.ResetsAt
	}
	if h.Window == "weekly" {
		return Windows{Weekly: w}
	}
	return Windows{Session: w}
}

func (w Windows) notReset(now time.Time) Windows {
	for _, is := range []**PlanWindow{&w.Session, &w.Weekly} {
		if *is != nil && !(*is).ResetsAt.After(now) {
			*is = nil
		}
	}
	return w
}

func AssessPlan(p Plan, statusLine, limitsHit Windows, limitPercent float64, now time.Time) Report {
	is := p.OrLater(statusLine).OrLater(limitsHit.notReset(now))
	r := Report{Kind: KindPlan, Fix: "wait for the plan's usage to reset, or raise llm.usage-limit", LimitPercent: limitPercent, FetchedAt: p.FetchedAt, ReadError: p.tryError, RecordedAt: statusLine.knownAt(), CantRead: p.CantRead()}
	for _, w := range []struct {
		name, length, words string
		known               *PlanWindow
	}{{"session", "5h", "5-hour", is.Session}, {"weekly", "7d", "weekly", is.Weekly}} {
		win := Window{Name: w.name, Length: w.length}
		if k := w.known; k != nil {
			used, resets := k.UsedPercent, k.ResetsAt
			if !resets.After(now) {
				used = 0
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
	if r.FetchedAt == nil && is == (Windows{}) {
		r.Windows = []Window{}
	}
	return r
}
