package ui

import (
	"image/color"
	"math"

	"fyne.io/fyne/v2/theme"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	flashFor  = 620.0
	emptyFor  = 420.0
	settleFor = 900.0
	ringFor   = 520.0
	marked    = 0.22
	beatTakes = 1600.0
	homeShare = 0.46
	homeRing  = 4.5
	homeGlow  = 9
)

type evaluatorMark struct {
	contract.RunStatusMark
	summary string
	status  contract.RunStatusNodeStatus
	opens   *contract.RunStatusTarget
	icon    string
	paint   func(p *painter, m evaluatorMark, l look)
	moves   func(m evaluatorMark, l look) bool
	written func(m evaluatorMark, l look) color.Color
}

type look struct {
	at            float64
	moving, still bool
	beat          float64
	hair          float64
	shown, under  *change
	lit           *connected
	group         string
	before        *evaluatorsDrawn
	yetToReach    func(when func(change) (int, bool)) bool
	colours       palette
	home          string
}

type palette struct {
	blue, background, paper, label, second, third, line, faint, hover color.Color
	health                                                            map[string]color.Color
}

func coloursNow() palette {
	over := func(share float64) color.Color {
		a, b := seeThrough(theme.Color(theme.ColorNameBackground), 1), seeThrough(theme.Color(theme.ColorNameForeground), 1)
		mix := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*share) }
		return color.NRGBA{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: 255}
	}
	p := palette{blue: theme.Color(theme.ColorNamePrimary), background: theme.Color(theme.ColorNameBackground), paper: theme.Color(theme.ColorNameOverlayBackground), label: theme.Color(theme.ColorNameForeground),
		second: theme.Color(theme.ColorNamePlaceHolder), third: theme.Color(theme.ColorNameDisabled), line: over(0.2), faint: over(0.115), hover: theme.Color(theme.ColorNameHover), health: map[string]color.Color{"none": theme.Color(theme.ColorNameDisabled)}}
	for health, name := range healthColours {
		p.health[health] = theme.Color(name)
	}
	return p
}

func (p palette) of(health string) color.Color {
	if c, ok := p.health[health]; ok {
		return c
	}
	return p.health["none"]
}

func (p palette) brought(l contract.RunStatusLight) color.Color {
	if l.Health == "" {
		return p.blue
	}
	return p.of(l.Health)
}

func marksIn(s *contract.RunStatus) []evaluatorMark {
	var marks []evaluatorMark
	for _, n := range s.Nodes {
		if d := n.Drawn; d != nil {
			marks = append(marks, evaluatorMark{RunStatusMark: contract.RunStatusMark{Key: n.Key, Group: d.Group, X: d.X, Y: d.Y, Width: d.Size, Height: d.Size, Label: d.Label, Says: d.Says},
				summary: d.Summary, status: n.Status, opens: d.Opens, icon: d.Icon, paint: paintStatus, moves: statusMoves})
		}
	}
	for _, m := range s.Graph.Evaluators.State {
		marks = append(marks, evaluatorMark{RunStatusMark: m, paint: paintState, moves: stateMoves, written: func(m evaluatorMark, l look) color.Color {
			if l.changed(m.Key) || l.lit.has(m.Key) {
				return l.colours.label
			}
			return l.colours.second
		}})
	}
	for _, m := range s.Graph.Evaluators.Each {
		marks = append(marks, evaluatorMark{RunStatusMark: m, paint: paintEvaluator, moves: evaluatorMoves, written: func(m evaluatorMark, l look) color.Color {
			if full, strength, _, _ := l.filled(m.Key); strength > 0.6 && full > 0.5 {
				return theme.Color(theme.ColorNameForegroundOnPrimary)
			}
			return l.colours.label
		}})
	}
	for _, m := range s.Graph.Evaluators.Ends {
		marks = append(marks, evaluatorMark{RunStatusMark: m, paint: paintEnd, moves: func(evaluatorMark, look) bool { return false }, written: func(_ evaluatorMark, l look) color.Color { return l.colours.second }})
	}
	return marks
}

func (m evaluatorMark) shape(more float64) []point {
	return rounded(m.X-m.Width/2-more, m.Y-m.Height/2-more, m.Width+2*more, m.Height+2*more, math.Inf(1))
}

func (l look) changed(key string) bool {
	return l.lit == nil && (l.shown != nil && l.shown.state[key] || l.under != nil && l.under.state[key])
}

func (l look) dimmed(key, group string) float64 {
	if l.lit != nil && !l.lit.has(key) || l.lit == nil && l.group != "" && group != l.group {
		return 0.28
	}
	return 1
}

func stateMoves(m evaluatorMark, l look) bool {
	return l.shown != nil && l.shown.state[m.Key] && l.at < flashFor
}

func paintState(p *painter, m evaluatorMark, l look) {
	colour := l.colours.third
	if m.Words != nil {
		colour = l.colours.second
	}
	if l.changed(m.Key) || l.lit.has(m.Key) {
		colour = l.colours.blue
	}
	p.shape(m.shape(0), colour, 1)
	if l.moving && stateMoves(m, l) {
		p.ring(func(more float64) []point { return disc(m.X, m.Y, 3+l.at/flashFor*13+more) }, 1.6, l.colours.blue, 0.7*(1-l.at/flashFor))
	}
}

func (l look) filled(key string) (full, strength float64, ran, same bool) {
	if l.lit != nil {
		return 0, 0, false, false
	}
	f, runs, since := contract.RunStatusFill{}, false, math.Inf(-1)
	if l.shown != nil {
		if f, runs = l.shown.fills[key]; runs {
			since = l.at - float64(f.To)
		}
	}
	if !runs && l.under != nil {
		if f, runs = l.under.fills[key]; runs {
			since = math.Inf(1)
		}
	}
	switch {
	case !runs || since < 0 && (l.at < float64(f.From) || !l.moving):
		return 0, 0, false, false
	case since < 0:
		return max(0.08, (l.at-float64(f.From))/max(float64(f.To-f.From), 1)), 1, true, false
	case f.New && l.moving:
		return 1, max(marked, 1-since/settleFor), true, false
	case f.New:
		return 1, marked, true, false
	case since < emptyFor && l.moving:
		return 1 - since/emptyFor, 0.9, true, true
	}
	return 0, 0, true, l.shown == nil || !l.shown.Quiet || since == math.Inf(1) || since < faintFor
}

func evaluatorMoves(m evaluatorMark, l look) bool {
	if l.shown == nil {
		return false
	}
	f, runs := l.shown.fills[m.Key]
	return runs && l.at >= float64(f.From) && l.at < float64(f.To)+settleFor
}

func paintEvaluator(p *painter, m evaluatorMark, l look) {
	full, strength, ran, same := l.filled(m.Key)
	p.shape(m.shape(0), l.colours.paper, 1)
	if full > 0 {
		left := m.X - m.Width/2
		p.shape(cutTo(m.shape(0), left, math.Inf(-1), left+m.Width*full, math.Inf(1)), l.colours.blue, strength)
	}
	edge, size, beside, least := l.colours.third, 0.7, 5.0, 0.9
	if m.Words != nil {
		size, beside, least = 1, 9, 1
	}
	if ran || l.lit.has(m.Key) {
		edge = l.colours.blue
	}
	p.ring(m.shape, max(least, l.hair*0.9), edge, 1)
	if !same {
		return
	}
	x := m.X + m.Width/2 + beside
	p.shape(disc(x, m.Y, 6.5*size), l.colours.background, 1)
	for _, y := range []float64{m.Y - 2*size, m.Y + 2*size} {
		p.line([]point{{x - 3.6*size, y}, {x + 3.6*size, y}}, 1.7*size, l.colours.blue, 1)
	}
}

func paintEnd(p *painter, m evaluatorMark, l look) {
	told := false
	if l.lit == nil && l.shown != nil {
		at, reached := l.shown.told[m.Key]
		told = reached && l.at >= float64(at)
	}
	edge := l.colours.third
	if told || l.lit.has(m.Key) {
		edge = l.colours.blue
	}
	p.shape(m.shape(0), l.colours.background, 1)
	p.ring(m.shape, 1.4, edge, 1)
	if told {
		p.shape(disc(m.X, m.Y, 1.6), l.colours.blue, 1)
	}
}

func (l look) toldSince(key string) float64 {
	if l.shown != nil && !math.IsInf(l.at, 1) {
		if at, reached := l.shown.told[key]; reached && l.at >= float64(at) {
			return l.at - float64(at)
		}
	}
	return math.Inf(1)
}

func (m evaluatorMark) beats(l look) bool {
	return m.paint != nil && m.summary != "" && !m.status.Idling && !l.still
}

func statusMoves(m evaluatorMark, l look) bool { return m.beats(l) || l.toldSince(m.Key) < ringFor }

func paintStatus(p *painter, m evaluatorMark, l look) {
	health, r := m.status.Health, m.Width/2
	if l.yetToReach(func(c change) (int, bool) { at, reached := c.told[m.Key]; return at, reached }) {
		if was, ok := l.before.mark(m.Key); ok {
			health = was.status.Health
		}
	}
	colour, beat, since := l.colours.of(health), 1.0, math.Inf(1)
	if m.beats(l) {
		beat = l.beat
	}
	if l.moving {
		since = l.toldSince(m.Key)
	}
	if gone := since / ringFor; gone < 1 {
		far := r*1.8 + 3
		if r > 20 {
			far = 21
		}
		p.ring(func(more float64) []point { return disc(m.X, m.Y, r+gone*far+more) }, 1.5, colour, 0.5*(1-gone))
	}
	if m.Key == l.home {
		p.shape(disc(m.X, m.Y, r+homeGlow), colour, 0.13)
		p.shape(m.shape(0), l.colours.paper, 1)
		p.ring(m.shape, homeRing, colour, beat)
		return
	}
	pop := 0.0
	if since < emptyFor {
		pop = r * 0.6 * math.Sin(math.Pi*since/emptyFor)
	}
	p.shape(m.shape(1.3), l.colours.background, 1)
	p.shape(m.shape(pop), colour, beat)
	if l.lit.has(m.Key) {
		p.ring(func(more float64) []point { return m.shape(2.5 + more) }, max(1.5, l.hair), l.colours.blue, 1)
	}
}

type connected struct {
	keys  map[string]bool
	lines map[int]bool
}

func (c *connected) has(key string) bool { return c != nil && c.keys[key] }

func (d *evaluatorsDrawn) connected(key string) *connected {
	c := &connected{keys: map[string]bool{key: true}, lines: map[int]bool{}}
	ends := func(l contract.RunStatusFlow) (string, string) { return l.From, l.To }
	back := func(l contract.RunStatusFlow) (string, string) { return l.To, l.From }
	for _, way := range []func(contract.RunStatusFlow) (string, string){ends, back} {
		follow, been := []string{key}, map[string]bool{key: true}
		for len(follow) > 0 {
			from := follow[0]
			follow = follow[1:]
			for i, l := range d.Lines {
				near, far := way(l)
				if near != from {
					continue
				}
				c.lines[i] = true
				if far != "" && !been[far] {
					been[far], c.keys[far] = true, true
					follow = append(follow, far)
				}
			}
		}
	}
	return c
}

func alignedAt(t contract.RunStatusText, width float32) float32 {
	switch t.Align {
	case "center":
		return width / 2
	case "right":
		return width
	}
	return 0
}
