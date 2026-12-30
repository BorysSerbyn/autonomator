package statustree

import (
	"reflect"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Node interface {
	Key() string
	Name() string
}

type UserDefined interface {
	Node
	DefinedByAFile()
}

type OnlySpeaksUp interface {
	Node
	SaysNothingWhileWell()
}

type Verdict struct {
	Problems   []problem.Problem
	OnNothing  bool
	NotTakenIn bool
	DueACheck  bool
	Untrusted  bool
	Paused     bool
	Runs       *Activity
	Outcome    runstatus.Outcome
	Offers     *Offer
	Combines   Combiner
	Shows      Shower
	Target     runstatus.Target
	Says       said.Text
	Elements   []runstatus.Element
	Elsewhere  *Judgement
}

type Activity struct {
	Off, Busy bool
	HoldsBack *problem.Problem
}

type Offer struct{ Of any }

type Combiner interface {
	Combined(offered []any) []problem.Problem
}

type Shower interface {
	Shown(is *Status) (row *runstatus.Entry, says said.Text)
}

type Judgement struct {
	Status runstatus.NodeStatus
	Passes []problem.Problem
	Below  []*Status
}

func (v Verdict) Checked() bool { return !v.NotTakenIn && !v.DueACheck }

func (v Verdict) off() bool { return v.Runs != nil && v.Runs.Off }

func (v Verdict) busy() bool { return v.Runs != nil && v.Runs.Busy }

type Status struct {
	Of Node
	Verdict
	Below     []*Status
	Row       *runstatus.Entry
	Combined  []problem.Problem
	unchecked bool
	is        runstatus.NodeStatus
	up        []*Status
	worst     int
	runs      runsBelow
}

type runsBelow int

const (
	noRuns runsBelow = iota
	allOff
	someOn
)

func StatusOf(of Node, v Verdict, below []*Status) *Status {
	s := &Status{Of: of, Verdict: v, Below: below, unchecked: !v.Checked()}
	if v.Elsewhere != nil {
		s.Below = slices.Concat(below, v.Elsewhere.Below)
	}
	if s.Target == (runstatus.Target{}) {
		s.Target = problem.TargetOf(of)
	}
	if v.Combines != nil {
		s.Combined = s.ItsOwn(append(v.Combines.Combined(Offered(below)), s.heldBackBy(below)...))
		v.Problems = slices.Concat(v.Problems, s.Combined)
		s.unchecked = s.unchecked || slices.ContainsFunc(below, func(b *Status) bool { return b.Offers != nil && !b.Checked() })
	}
	s.Problems = s.ItsOwn(v.Problems)
	if s.off() {
		slices.SortStableFunc(s.Problems, passedUpFirst)
	}
	s.workOut()
	if v.Shows != nil {
		s.Row, s.Says = v.Shows.Shown(s)
	}
	return s
}

func (s *Status) heldBackBy(below []*Status) (ps []problem.Problem) {
	for _, b := range below {
		if s.Runs != nil && b.Runs != nil && b.Runs.HoldsBack != nil {
			ps = append(ps, *b.Runs.HoldsBack)
		}
	}
	return ps
}

func (s *Status) ItsOwn(ps []problem.Problem) []problem.Problem {
	its := make([]problem.Problem, len(ps))
	for i, p := range ps {
		p.On = s.Of
		if p.Opens == (runstatus.Target{}) {
			p.Opens = s.Target
		}
		its[i] = p
	}
	return its
}

func Offered(below []*Status) (offered []any) {
	for _, b := range below {
		if b.Offers != nil && b.Offers.Of != nil && b.Checked() {
			offered = append(offered, b.Offers.Of)
		}
	}
	return offered
}

func (s *Status) workOut() {
	own, passesBelow := s.passed()
	s.up, s.is.Idling, s.worst = []*Status{s}, !s.busy(), worst(own)
	switch {
	case s.off():
		s.runs = allOff
	case s.Runs != nil:
		s.runs = someOn
	}
	passesBelow = passesBelow && problem.Blocking(own) == nil
	seen := map[string]bool{s.Of.Key(): true}
	for _, b := range s.Below {
		s.is.Idling = s.is.Idling && b.is.Idling
		if s.Runs == nil {
			s.runs = max(s.runs, b.runs)
		}
		if passesBelow {
			s.worst = max(s.worst, b.worst)
			s.up = addTo(s.up, seen, b.up...)
		}
	}
	s.is.Health = health(s.worst, s.runs)
	if j := s.Elsewhere; j != nil {
		s.is, s.runs = j.Status, someOn
		if j.Status.Health == runstatus.HealthNone {
			s.runs = allOff
		}
	}
}

func addTo(to []*Status, seen map[string]bool, more ...*Status) []*Status {
	for _, s := range more {
		if key := s.Of.Key(); !seen[key] {
			seen[key] = true
			to = append(to, s)
		}
	}
	return to
}

func (s *Status) Same(as *Status) bool {
	return s == as || s.Of == as.Of && slices.Equal(s.Below, as.Below) && reflect.DeepEqual(s.Verdict, as.Verdict)
}

func (s *Status) Is() runstatus.NodeStatus { return s.is }

func (s *Status) Health() runstatus.Health {
	if s == nil {
		return runstatus.HealthNone
	}
	return s.is.Health
}

func (s *Status) passed() (problems []problem.Problem, below bool) {
	if j := s.Elsewhere; j != nil {
		return j.Passes, true
	}
	if !s.off() {
		return s.Problems, true
	}
	return slices.DeleteFunc(slices.Clone(s.Problems), func(p problem.Problem) bool { return !p.PassesPause }), false
}

func passedUpFirst(a, b problem.Problem) int {
	switch {
	case a.PassesPause == b.PassesPause:
		return 0
	case a.PassesPause:
		return -1
	}
	return 1
}

func health(worst int, runs runsBelow) runstatus.Health {
	switch {
	case worst == 2:
		return runstatus.HealthError
	case worst == 1:
		return runstatus.HealthAttention
	case runs == allOff:
		return runstatus.HealthNone
	}
	return runstatus.HealthOK
}

func worst(ps []problem.Problem) int {
	w := 0
	for _, p := range ps {
		switch p.Severity {
		case problem.Error:
			return 2
		case problem.Attention:
			w = 1
		}
	}
	return w
}
