package ui

import (
	"math"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func inMilliseconds(n int) time.Duration { return time.Duration(n) * time.Millisecond }

type followedChange struct {
	*contract.RunStatusFollowedShown
	state   map[string]bool
	fills   map[string]contract.RunStatusFollowedFill
	reach   map[string]int
	arrives map[int]int
	graphs  map[string]contract.RunStatusFollowedArrival
}

func changeOf(shown *contract.RunStatusFollowedShown) *followedChange {
	if shown == nil {
		return nil
	}
	c := &followedChange{shown, map[string]bool{}, map[string]contract.RunStatusFollowedFill{}, map[string]int{}, map[int]int{}, cameInto(shown.Play.Graphs)}
	for _, key := range shown.Play.State {
		c.state[key] = true
	}
	for _, f := range shown.Play.Fills {
		c.fills[f.Mark] = f
	}
	for _, r := range shown.Play.Reach {
		c.reach[r.Key] = r.At
	}
	for _, l := range shown.Play.Lights {
		c.arrives[l.Line] = l.To
	}
	return c
}

func cameInto(graphs []contract.RunStatusFollowedArrival) map[string]contract.RunStatusFollowedArrival {
	into := map[string]contract.RunStatusFollowedArrival{}
	for _, g := range graphs {
		into[g.Key] = g
	}
	return into
}

type followedDrawn struct {
	*contract.RunStatusFollowed
	marks        map[string]*contract.RunStatusFollowedMark
	rows         map[string]*contract.RunStatusFollowedRow
	written      map[string]string
	brought      map[[2]string]string
	legend       map[string]contract.RunStatusFollowedGraph
	shown, quiet *followedChange
	isLayered    bool
}

func followedIn(f *contract.RunStatusFollowed) *followedDrawn {
	d := &followedDrawn{f, map[string]*contract.RunStatusFollowedMark{}, map[string]*contract.RunStatusFollowedRow{}, map[string]string{}, map[[2]string]string{}, map[string]contract.RunStatusFollowedGraph{}, changeOf(f.Shown), changeOf(f.Quiet), slices.ContainsFunc(f.Marks, func(m contract.RunStatusFollowedMark) bool { return m.Under })}
	for i := range f.Marks {
		d.marks[f.Marks[i].Key] = &f.Marks[i]
	}
	for i := range f.Rows {
		d.rows[f.Rows[i].Key] = &f.Rows[i]
	}
	for _, t := range f.Texts {
		if t.Key != "" {
			d.written[t.Key] = t.Text
		}
	}
	for _, l := range f.Lines {
		d.brought[[2]string{l.From, l.To}] = l.Health
	}
	for _, g := range f.Graphs {
		d.legend[g.Word] = g
	}
	return d
}

func (d *followedDrawn) lists(key string) bool {
	return slices.ContainsFunc(d.Changes.Each, func(c contract.RunStatusFollowedChange) bool { return c.Key == key })
}

func (d *followedDrawn) sameRows(as *followedDrawn) bool {
	return slices.Equal(d.Asked.Open, as.Asked.Open) &&
		slices.EqualFunc(d.Rows, as.Rows, func(a, b contract.RunStatusFollowedRow) bool { return a.Key == b.Key })
}

type followedPlay struct {
	*followedChange
	again, quiet bool
	from         time.Time
}

type followedPlayer struct {
	still       bool
	ask         func(contract.RunStatusFollowedAsked)
	question    contract.RunStatusFollowedAsked
	now, before *followedDrawn
	playing     *followedPlay
	played      *followedChange
	passing     *contract.RunStatusFollowedChange
	passed      time.Time
	waiting     []contract.RunStatusFollowedChange
	replays     bool
}

func (p *followedPlayer) asks(next contract.RunStatusFollowedAsked) {
	if next.Graph != p.question.Graph {
		p.playing, p.played, p.passing, p.waiting, p.replays = nil, nil, nil, nil, true
	}
	p.question = next
	p.ask(next)
}

func (p *followedPlayer) comes(d *followedDrawn, at time.Time) {
	was := p.now
	elsewhere := was == nil || was.Asked.Graph != d.Asked.Graph
	moved := !elsewhere && !d.sameRows(was)
	if !p.news() {
		if p.before = was; elsewhere {
			p.before = d
		}
	}
	p.now = d
	p.keepsPlaying(d)
	if p.played != nil {
		p.played = d.shown
	}
	if was != nil {
		for _, c := range slices.Backward(d.Changes.Each) {
			if !was.lists(c.Key) {
				p.waiting = append(p.waiting, c)
			}
		}
	}
	p.waiting = slices.DeleteFunc(p.waiting, func(c contract.RunStatusFollowedChange) bool { return !d.lists(c.Key) })
	if len(p.waiting) > d.Pace.Waiting {
		p.waiting = p.waiting[len(p.waiting)-1:]
	}
	idle := func() bool { return p.playing == nil && p.passing == nil }
	switch {
	case (p.replays || was == nil) && d.shown != nil:
		wait := inMilliseconds(d.Pace.Settles)
		if was == nil || p.still {
			wait = 0
		}
		p.play(d.shown, true, at.Add(wait))
	case idle() && moved:
		p.next(at.Add(inMilliseconds(d.Pace.Slides)))
	case idle():
		p.next(at)
	}
	p.replays = false
	if quiet := d.quiet; quiet != nil && was != nil && (was.quiet == nil || was.quiet.Key != quiet.Key) && idle() && len(p.waiting) == 0 {
		p.playing = &followedPlay{quiet, false, true, at}
	}
}

func (p *followedPlayer) keepsPlaying(d *followedDrawn) {
	switch {
	case p.playing == nil:
	case d.shown != nil && d.shown.Key == p.playing.Key:
		p.playing.followedChange = d.shown
	case d.quiet != nil && d.quiet.Key == p.playing.Key:
		p.playing.followedChange = d.quiet
	default:
		p.playing = nil
	}
}

func (p *followedPlayer) play(c *followedChange, again bool, from time.Time) {
	p.playing, p.played, p.passing = &followedPlay{c, again, false, from}, nil, nil
}

func (p *followedPlayer) next(at time.Time) {
	if len(p.waiting) == 0 {
		return
	}
	c := p.waiting[0]
	switch {
	case c.Here == "":
		p.passing, p.passed, p.waiting = &c, at.Add(inMilliseconds(p.now.Pace.Passes)), p.waiting[1:]
	case p.now.shown == nil || p.now.shown.Key != c.Key:
		p.asks(c.Press)
	default:
		p.waiting = p.waiting[1:]
		p.play(p.now.shown, false, at)
	}
}

func (p *followedPlayer) again(c contract.RunStatusFollowedChange, at time.Time) {
	p.waiting = nil
	if p.now.shown != nil && p.now.shown.Key == c.Key {
		p.play(p.now.shown, true, at)
		return
	}
	p.replays = true
	p.asks(c.Press)
}

func (p *followedPlayer) busy() bool { return p.playing != nil || p.passing != nil }

func (p *followedPlayer) advance(at time.Time) {
	switch {
	case p.passing != nil && !at.Before(p.passed):
		p.passing, p.before = nil, p.now
		p.next(at)
	case p.playing != nil && p.isOver(at):
		if !p.playing.quiet {
			p.played = p.now.shown
		}
		p.playing, p.before = nil, p.now
		p.next(at)
	}
}

func (p *followedPlayer) steps(since time.Duration) int {
	return max(0, int(since/inMilliseconds(p.now.Pace.Steps)))
}

func (p *followedPlayer) isOver(at time.Time) bool {
	since := at.Sub(p.playing.from)
	if p.still {
		return p.steps(since) >= len(p.playing.Play.Steps)
	}
	return since > inMilliseconds(p.playing.Play.Took)
}

func (p *followedPlayer) elapsed(at time.Time) float64 {
	if p.playing == nil {
		return math.Inf(1)
	}
	since := at.Sub(p.playing.from)
	if steps := p.playing.Play.Steps; p.still {
		if len(steps) == 0 {
			return 0
		}
		return float64(steps[min(p.steps(since), len(steps)-1)])
	}
	return float64(since.Microseconds()) / 1000
}

func (p *followedPlayer) turned(at time.Time) int {
	if p.playing == nil {
		return -1
	}
	since, turns := p.elapsed(at), p.playing.Play.Turns
	if p.still {
		turns = p.playing.Play.Steps
	}
	return len(turns) - len(slices.DeleteFunc(slices.Clone(turns), func(t int) bool { return float64(t) <= since }))
}

func (p *followedPlayer) change() *followedChange {
	if p.playing != nil {
		return p.playing.followedChange
	}
	return p.played
}

func (p *followedPlayer) news() bool { return p.playing != nil && !p.playing.again }

func (p *followedPlayer) comesAt(key string) (at int, comes bool) {
	if !p.news() || p.before.marks[key] != nil {
		return 0, false
	}
	at, comes = p.playing.reach[key]
	return at, comes
}

func (p *followedPlayer) isLanding(at time.Time) bool {
	if p.playing == nil {
		return false
	}
	for key := range p.playing.reach {
		if reached, comes := p.comesAt(key); comes && within(p.elapsed(at)-float64(reached), landsIn) {
			return true
		}
	}
	return false
}

func (p *followedPlayer) quiet() bool { return p.playing != nil && p.playing.quiet }

func (p *followedPlayer) got(key string, at float64) bool {
	c := p.change()
	if c == nil {
		return false
	}
	reached, does := c.reach[key]
	return does && at >= float64(reached)
}

func (p *followedPlayer) yetToReach(key string, at float64) bool {
	if !p.news() {
		return false
	}
	reached, does := p.playing.reach[key]
	return does && at < float64(reached)
}
