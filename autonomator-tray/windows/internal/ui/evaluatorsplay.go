package ui

import (
	"math"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	stepTook    = 170 * time.Millisecond
	mostWaiting = 2
	faintFor    = 1200
)

type evaluatorsDrawn struct {
	*contract.RunStatusEvaluators
	width, height float64
	marks         []evaluatorMark
	at            map[string]int
	routes        []route
	brought       map[[2]string]string
	changes       map[string]change
}

type change struct {
	contract.RunStatusChange
	state map[string]bool
	fills map[string]contract.RunStatusFill
	lit   map[int]int
	told  map[string]int
	steps []int
	turns []int
}

func evaluatorsIn(s *contract.RunStatus) *evaluatorsDrawn {
	e := s.Graph.Evaluators
	d := &evaluatorsDrawn{RunStatusEvaluators: e, width: s.Graph.Width, height: s.Graph.Height, marks: marksIn(s), at: map[string]int{}, brought: map[[2]string]string{}, changes: map[string]change{}}
	for i, m := range d.marks {
		d.at[m.Key] = i
	}
	for _, l := range e.Lines {
		d.routes = append(d.routes, routed(l.Points))
		d.brought[[2]string{l.From, l.To}] = l.Health
	}
	for _, c := range e.Changes {
		d.changes[c.Key] = indexed(c)
	}
	return d
}

func indexed(c contract.RunStatusChange) change {
	i := change{RunStatusChange: c, state: map[string]bool{}, fills: map[string]contract.RunStatusFill{}, lit: map[int]int{}, told: map[string]int{}}
	for _, key := range c.Play.State {
		i.state[key] = true
	}
	for _, l := range c.Play.Lights {
		i.lit[l.Line] = l.To
		i.steps, i.turns = append(i.steps, l.From), append(i.turns, l.To, l.To+faintFor)
	}
	for _, f := range c.Play.Fills {
		i.fills[f.Evaluator] = f
		i.steps, i.turns = append(i.steps, f.To), append(i.turns, f.From, f.To)
	}
	for _, a := range slices.Concat(c.Play.Statuses, c.Play.Ends) {
		i.told[a.Key] = a.At
		i.steps, i.turns = append(i.steps, a.At), append(i.turns, a.At)
	}
	slices.Sort(i.steps)
	i.steps = slices.Compact(i.steps)
	return i
}

func (d *evaluatorsDrawn) mark(key string) (evaluatorMark, bool) {
	i, ok := d.at[key]
	if !ok {
		return evaluatorMark{}, false
	}
	return d.marks[i], true
}

type player struct {
	still   bool
	now     *evaluatorsDrawn
	before  *evaluatorsDrawn
	playing *playing
	waiting []string
	played  []string
	marked  string
}

type playing struct {
	change
	again bool
	from  time.Time
}

func (p *player) comes(drawn *evaluatorsDrawn, at time.Time) {
	last := p.now
	p.now = drawn
	if last == nil {
		p.before = drawn
	}
	gone := func(key string) bool { _, ok := drawn.changes[key]; return !ok }
	if gone(p.marked) {
		p.marked = ""
	}
	p.waiting = slices.DeleteFunc(p.waiting, gone)
	if p.playing != nil {
		if c, ok := drawn.changes[p.playing.Key]; ok {
			p.playing.change = c
		} else {
			p.playing = nil
		}
	}
	for _, c := range drawn.Changes {
		if last == nil && !c.Quiet {
			p.play(c.Key, true, at)
			return
		}
	}
	if last == nil {
		return
	}
	for _, c := range slices.Backward(drawn.Changes) {
		if _, seen := last.changes[c.Key]; !seen {
			p.waiting = append(p.waiting, c.Key)
		}
	}
	switch {
	case p.playing == nil:
		p.next(at)
	case len(p.waiting) > 0 && (p.playing.again || p.playing.Quiet):
		p.over(at)
	}
}

func (p *player) play(key string, again bool, at time.Time) {
	p.playing = &playing{change: p.now.changes[key], again: again, from: at}
}

func (p *player) replay(key string, at time.Time) {
	p.waiting, p.played, p.before = nil, nil, p.now
	p.play(key, true, at)
}

func (p *player) next(at time.Time) {
	quiet := func(key string) bool { return p.now.changes[key].Quiet }
	if slices.ContainsFunc(p.waiting, func(key string) bool { return !quiet(key) }) {
		p.waiting = slices.DeleteFunc(p.waiting, quiet)
	}
	if len(p.waiting) > mostWaiting {
		p.waiting = p.waiting[len(p.waiting)-1:]
	}
	if len(p.waiting) == 0 {
		p.before, p.played = p.now, nil
		return
	}
	key := p.waiting[0]
	p.waiting = p.waiting[1:]
	p.play(key, false, at)
}

func (p *player) over(at time.Time) {
	if !p.playing.Quiet {
		p.marked = p.playing.Key
	}
	if !p.playing.again {
		p.played = append(p.played, p.playing.Key)
	}
	p.playing = nil
	p.next(at)
}

func (p *player) advance(at time.Time) {
	if p.playing == nil {
		return
	}
	since := at.Sub(p.playing.from)
	if p.still && int(since/stepTook) >= len(p.playing.steps) || !p.still && since > time.Duration(p.playing.Play.Took)*time.Millisecond {
		p.over(at)
	}
}

func (p *player) elapsed(at time.Time) float64 {
	switch {
	case p.playing == nil:
		return math.Inf(1)
	case p.still && len(p.playing.steps) == 0:
		return 0
	case p.still:
		return float64(p.playing.steps[min(int(at.Sub(p.playing.from)/stepTook), len(p.playing.steps)-1)])
	}
	return float64(at.Sub(p.playing.from).Microseconds()) / 1000
}

func (p *player) turned(at time.Time) int {
	if p.playing == nil {
		return -1
	}
	turned, now := 0, p.elapsed(at)
	for _, t := range p.playing.turns {
		if float64(t) <= now {
			turned++
		}
	}
	return turned
}

func (p *player) shown() string {
	if p.playing != nil && !p.playing.Quiet {
		return p.playing.Key
	}
	return p.marked
}

func (p *player) yetToReach(at float64, when func(change) (int, bool)) bool {
	if p.playing == nil || p.playing.again || slices.ContainsFunc(p.played, func(key string) bool { _, reached := when(p.now.changes[key]); return reached }) {
		return false
	}
	if arrives, reached := when(p.playing.change); reached {
		return at < float64(arrives)
	}
	return slices.ContainsFunc(p.waiting, func(key string) bool { _, reached := when(p.now.changes[key]); return reached })
}
