package usage

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPlan(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	reads := 0
	limits := []Limit{
		{Kind: "session", Percent: 62, ResetsAt: now.Add(2 * time.Hour)},
		{Kind: "weekly_all", Percent: 20, ResetsAt: now.Add(72 * time.Hour)},
		{Kind: "weekly_scoped", Model: "Fable", Percent: 95, ResetsAt: now.Add(72 * time.Hour)},
	}
	fetch := func() ([]Limit, error) { reads++; return limits, nil }
	refreshed := func(p Plan, after time.Duration, fetch func() ([]Limit, error)) Plan {
		return p.refreshed(10*time.Minute, now.Add(after), fetch)
	}
	assess := func(p Plan, limit float64, after time.Duration) Report {
		return AssessPlan(p, Windows{}, Windows{}, limit, now.Add(after))
	}
	p := refreshed(Plan{}, 0, fetch)
	r := assess(p, 50, 0)
	if !r.Over || !strings.Contains(r.Reason, "5-hour usage is at 62%, past llm.usage-limit (50%)") || r.FetchedAt == nil {
		t.Errorf("over 50%%: %+v", r)
	}
	if len(r.Models) != 1 || r.Models[0].Model != "Fable" {
		t.Errorf("models: %+v", r.Models)
	}
	if r := assess(p, 80, 0); r.Over {
		t.Errorf("a single model's weekly limit applied: %+v", r)
	}
	if p = refreshed(p, 5*time.Minute, fetch); reads != 1 {
		t.Errorf("read %d times within 10 minutes", reads)
	}
	if p = refreshed(p, 11*time.Minute, fetch); reads != 2 {
		t.Errorf("an old reading wasn't read again (%d reads)", reads)
	}
	if r := assess(p, 50, 3*time.Hour); r.Over || *r.Windows[0].UsedPercent != 0 {
		t.Errorf("after the reset: %+v", r)
	}
	failing := func() ([]Limit, error) { return nil, errors.New("rate limited") }
	p = refreshed(p, 30*time.Minute, failing)
	if r := assess(p, 50, 30*time.Minute); !r.Over || r.ReadError != "rate limited" || r.CantRead {
		t.Errorf("after a failed read: %+v", r)
	}
	p = refreshed(refreshed(p, 41*time.Minute, failing), 52*time.Minute, failing)
	if !p.CantRead() {
		t.Errorf("readable after 3 failed tries in a row: %+v", p)
	}
	if p = refreshed(p, 63*time.Minute, fetch); p.CantRead() {
		t.Errorf("can't be read after a reading: %+v", p)
	}
	noReport := func() ([]Limit, error) { return nil, fmt.Errorf("claude: %w", Unreadable("no usage report")) }
	if p = refreshed(p, 74*time.Minute, noReport); !p.CantRead() {
		t.Errorf("readable after an answer without a report: %+v", p)
	}
	if r := assess(refreshed(Plan{}, 0, failing), 50, 0); r.Over || len(r.Windows) != 0 {
		t.Errorf("unknown plan: %+v", r)
	}
}

func TestTheLatestWordOnAPlansWindowStands(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	path, tomorrow := filepath.Join(t.TempDir(), "status-line.json"), now.Add(24*time.Hour)
	at := func(percent float64) *PlanWindow { return &PlanWindow{UsedPercent: percent, ResetsAt: tomorrow} }
	plan := Plan{Windows: Windows{at(10), at(20)}.at(now), FetchedAt: &now}
	hit := (&LimitHit{Window: "weekly", ResetsAt: &tomorrow}).Windows(now.Add(2 * time.Minute))
	used := func(p Plan, hit Windows, after time.Duration) (session, weekly float64) {
		t.Helper()
		saw, err := StatusLineSaw(path)
		if err != nil {
			t.Fatal(err)
		}
		r := AssessPlan(p, saw, hit, 100, now.Add(after))
		return *r.Windows[0].UsedPercent, *r.Windows[1].UsedPercent
	}
	if s, w := used(plan, Windows{}, 0); s != 10 || w != 20 {
		t.Fatalf("as read: %v, %v", s, w)
	}
	if err := errors.Join(RecordStatusLine(path, Windows{Weekly: at(25)}, now.Add(-time.Minute)), RecordStatusLine(path, Windows{Session: at(33)}, now.Add(time.Minute))); err != nil {
		t.Fatal(err)
	}
	if s, w := used(plan, Windows{}, time.Minute); s != 33 || w != 20 {
		t.Fatalf("what the status line saw since: %v, %v", s, w)
	}
	if s, w := used(plan, hit, 2*time.Minute); s != 33 || w != 100 {
		t.Fatalf("a limit hit since: %v, %v", s, w)
	}
	if r := AssessPlan(plan, Windows{}, hit, 100, now.Add(2*time.Minute)); !r.Over || !strings.Contains(r.Reason, "weekly limit is reached") {
		t.Fatalf("a limit hit: %+v", r)
	}
	if s, w := used(plan, hit, 25*time.Hour); s != 0 || w != 0 {
		t.Fatalf("once all have reset: %v, %v", s, w)
	}
	unknown := (&LimitHit{Window: "session"}).Windows(now)
	if r := AssessPlan(Plan{}, Windows{}, unknown, 100, now.Add(59*time.Minute)); !r.Over || *r.Windows[0].UsedPercent != 100 {
		t.Fatalf("a limit that doesn't say when it resets: %+v", r)
	}
	if r := AssessPlan(Plan{}, Windows{}, unknown, 100, now.Add(time.Hour)); r.Over || len(r.Windows) != 0 {
		t.Fatalf("an hour later: %+v", r)
	}
}

func TestAssessBudget(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	b := Budgets{Window: 5 * time.Hour, WindowUSD: 1, WeeklyUSD: 20}
	runs := []Run{
		{now.Add(-time.Hour), 0.6},
		{now.Add(-4 * time.Hour), 0.5},
		{now.Add(-6 * time.Hour), 3},
		{now.Add(-8 * 24 * time.Hour), 50},
	}
	r := AssessBudget(runs, b, now)
	if r.Kind != "budget" || !r.Over || !strings.Contains(r.Reason, "last 5h is $1.10, past its $1.00 budget") {
		t.Errorf("over the short window: %+v", r)
	}
	if w := r.Windows[1]; w.Length != "7d" || *w.SpentUSD < 4.09 || *w.SpentUSD > 4.11 || w.Over {
		t.Errorf("week: %+v", w)
	}
	if r := AssessBudget(runs, Budgets{Window: 5 * time.Hour}, now); r.Over {
		t.Errorf("no budgets: %+v", r)
	}
}
