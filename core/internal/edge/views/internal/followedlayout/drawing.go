package followedlayout

import (
	"cmp"
	"math"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/lettering"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/routes"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/tenths"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	state     = "state"
	told      = "told"
	evaluator = "evaluator"
	status    = "status"
	app       = "app"
	endOfAll  = "end"
	reached   = "reached"
	box       = "box"

	second, third, accent, onAccent = "second", "third", "accent", "onAccent"

	pillHeight, pillSize    = 21.0, 11.5
	miniWidth, miniHeight   = 14.0, 6.4
	textSize, smallTextSize = 12.0, 11.0
)

type at = runstatus.Point

type mark struct {
	runstatus.FollowedMark
	evaluators []*Evaluator
	pieces     []string
	onlyFor    *Evaluator
	thing      *Thing
	inFull     string
	fold       string
	lane       float64
	stacked    bool
	many       bool
	with       *mark
	inside     bool
}

func (m *mark) left() at {
	return at{X: m.X - m.Width/2, Y: m.Y}
}

func (m *mark) right() at {
	return at{X: m.X + m.Width/2, Y: m.Y}
}

type line struct {
	runstatus.FollowedLine
	count     int
	thickens  bool
	brings    []*Evaluator
	forOnly   []*Evaluator
	forPieces []string
	after     bool
	length    float64
}

type route struct {
	points []runstatus.FollowedPoint
	faint  bool
	unseen bool
	wide   bool
	after  bool
}

type layout struct {
	*drawn
	word               string
	width, height      float64
	tall               bool
	opened             openings
	shown              *Change
	marks              []*mark
	named              map[string]*mark
	holds              map[*Evaluator]*mark
	pieceAt            map[string]*mark
	lines              []*line
	between            map[[2]string]*line
	rowNames           map[string]string
	rows               []runstatus.FollowedRow
	frames             []runstatus.Frame
	joints             []runstatus.FollowedPoint
	icons              []runstatus.FollowedIcon
	texts              []runstatus.FollowedText
	headings           []runstatus.FollowedHeading
	drawnWide, drawnTo float64
	stays              float64
	reveal             *runstatus.FollowedSpan
	ends               map[string]string
}

func (l *layout) put(m mark) *mark {
	is := &m
	if is.Key == "" {
		is.Key = is.evaluators[0].Name
	}
	l.marks = append(l.marks, is)
	l.named[is.Key] = is
	if is.inside {
		return is
	}
	for _, e := range is.evaluators {
		l.holds[e] = is
	}
	for _, p := range is.pieces {
		l.pieceAt[l.pieceFor(p, is.onlyFor)] = is
	}
	return is
}

func (l *layout) pieceFor(piece string, only *Evaluator) string {
	if only == nil {
		return piece
	}
	return piece + "\x00" + only.Name
}

func (l *layout) source(piece string, e *Evaluator) *mark {
	if own := l.pieceAt[l.pieceFor(piece, e)]; own != nil {
		return own
	}
	return l.pieceAt[piece]
}

func (l *layout) notYetHeld(pieces []string) []string {
	return slices.DeleteFunc(pieces, func(p string) bool { return l.pieceAt[p] != nil })
}

type sized struct {
	size, height, least float64
	inFull              string
}

func (l *layout) pill(m mark, x, y float64, says string, s sized) *mark {
	m.Kind, m.X, m.Y, m.Height, m.inFull, m.Dashed = evaluator, x, y, cmp.Or(s.height, pillHeight), s.inFull, s.inFull != ""
	size, room := cmp.Or(s.size, pillSize), 18.0
	if m.Dashed {
		says, room = says+" ↗", 20
	}
	m.Width = max(s.least, lettering.Width(says, size)+room)
	is := l.put(m)
	l.write(runstatus.FollowedText{Text: says, X: x, Y: y + .5, Size: size, Align: "center", Of: is.Key, Stays: m.Stays})
	return is
}

func (l *layout) mini(m mark, x, y, scale float64) *mark {
	m.Kind, m.X, m.Y, m.Width, m.Height = evaluator, x, y, miniWidth*scale, miniHeight*scale
	return l.put(m)
}

func (l *layout) disc(m mark, x, y, radius float64) *mark {
	m.X, m.Y, m.Width, m.Height = x, y, 2*radius, 2*radius
	return l.put(m)
}

func (l *layout) port(m mark, x, y, height float64, pieces []string) *mark {
	m.Kind, m.X, m.Y, m.Width, m.Height, m.pieces = state, x, y, 3.2, height, l.notYetHeld(pieces)
	return l.put(m)
}

func (l *layout) write(t runstatus.FollowedText) {
	if t.Text != "" {
		t.Size = cmp.Or(t.Size, textSize)
		l.texts = append(l.texts, t)
	}
}

func (l *layout) icon(name string, x, y, size float64, of string) {
	l.icons = append(l.icons, runstatus.FollowedIcon{Name: name, X: x, Y: y, Size: size, Tone: second, Of: of})
}

func (l *layout) link(from, to *mark, brings *Evaluator, how func() route) {
	key := [2]string{from.Key, to.Key}
	is := l.between[key]
	if is == nil {
		r := how()
		is = &line{FollowedLine: runstatus.FollowedLine{From: from.Key, To: to.Key, Points: r.points, Faint: r.faint, Unseen: r.unseen}, thickens: r.wide, after: r.after}
		l.lines = append(l.lines, is)
		l.between[key] = is
	}
	if is.count++; brings != nil {
		is.brings = append(is.brings, brings)
	}
}

func (l *layout) wire(way func(from, to *mark, e, heard *Evaluator) route) {
	for _, e := range l.Each {
		to := l.holds[e]
		if to == nil || to.inFull != "" {
			continue
		}
		for _, p := range e.State {
			if from := l.source(p, e); from != nil && from != to {
				l.link(from, to, nil, func() route { return way(from, to, e, nil) })
			}
		}
		for _, heard := range e.Hears {
			if from := l.holds[heard]; from != nil && from != to {
				l.link(from, to, heard, func() route { return way(from, to, e, heard) })
			}
		}
	}
}

func (l *layout) joint(x, y float64) {
	p := runstatus.FollowedPoint{LinePoint: runstatus.LinePoint{Point: tenths.Point(x, y)}}
	if !slices.ContainsFunc(l.joints, func(is runstatus.FollowedPoint) bool { return is.Point == p.Point }) {
		l.joints = append(l.joints, p)
	}
}

func plain(points ...at) []runstatus.FollowedPoint {
	are := make([]runstatus.FollowedPoint, len(points))
	for i, p := range points {
		are[i].Point = p
	}
	return are
}

func bent(turn float64, points ...at) []runstatus.FollowedPoint {
	are := plain(points...)
	for i := 1; i < len(are)-1; i++ {
		are[i].Turn = turn
	}
	return are
}

func curve(from, to at) []runstatus.FollowedPoint {
	middle := (from.X + to.X) / 2
	are := plain(from, to)
	are[1].Bend = []at{{X: middle, Y: from.Y}, {X: middle, Y: to.Y}}
	return are
}

func straight(from, to at) []runstatus.FollowedPoint {
	if math.Abs(from.Y-to.Y) < 1 {
		return plain(from, to)
	}
	return curve(from, to)
}

func along(turn float64, from at, lane float64, to at) []runstatus.FollowedPoint {
	return bent(turn, from, at{X: lane, Y: from.Y}, at{X: lane, Y: to.Y}, to)
}

func staying(points []runstatus.FollowedPoint, last int) []runstatus.FollowedPoint {
	for i := len(points) - last; i < len(points); i++ {
		points[i].Stays = true
	}
	return points
}

func lengthOf(points []runstatus.FollowedPoint) float64 {
	are := make([]runstatus.LinePoint, len(points))
	for i, p := range points {
		are[i] = p.LinePoint
	}
	return routes.Length(are)
}

func (l *layout) heading(title, says string, x float64, press *runstatus.FollowedAsked) {
	l.headings = append(l.headings, runstatus.FollowedHeading{Title: title, Says: says, X: x, Press: press})
}

type row struct {
	key, name, more, icon     string
	x, y, width, height       float64
	nameTo, textY, size, head float64
	bold, open                bool
	press                     *runstatus.FollowedAsked
	says                      []string
}

func (l *layout) row(r row) {
	r.size, r.textY = cmp.Or(r.size, textSize), cmp.Or(r.textY, r.y+r.height/2)
	is := runstatus.FollowedRow{Key: r.key, X: r.x - 2, Y: r.y, Width: r.width, Height: r.height, Head: r.head, Open: r.open, Press: r.press}
	x := r.x
	if l.tall {
		x += 4
	}
	if r.press != nil {
		is.Arrow = &at{X: x + 4, Y: r.textY}
		is.Label, is.Says, is.Does = r.name, r.says, "Click to see each part by name"
		if r.open {
			is.Does = "Click to close it"
		}
	}
	if x += r.size*1.1 + 2; r.icon != "" {
		l.icon(r.icon, x+r.size*.5, r.textY, r.size*1.1, r.key)
		x += r.size * 1.45
	}
	name := lettering.Cut(r.name, r.size, cmp.Or(r.nameTo, r.x+r.width)-x-2)
	l.write(runstatus.FollowedText{Text: name, X: x, Y: r.textY, Size: r.size, Bold: r.bold, Of: r.key})
	if r.more != "" {
		wide := lettering.Width(name, r.size)
		if r.bold {
			wide *= lettering.Bold
		}
		l.write(runstatus.FollowedText{Key: "more of " + r.key, Text: r.more, X: x + wide + r.size*.6, Y: r.textY, Size: max(smallTextSize, r.size*.95), Tone: second, Of: r.key})
	}
	l.rowNames[r.key] = r.name
	l.rows = append(l.rows, is)
}

func ofState(evaluators ...*Evaluator) (pieces []string) {
	for _, e := range evaluators {
		if e != nil {
			for _, p := range e.State {
				if !slices.Contains(pieces, p) {
					pieces = append(pieces, p)
				}
			}
		}
	}
	return pieces
}

func (d *drawn) butTheTick(pieces []string) []string {
	return slices.DeleteFunc(pieces, func(p string) bool { return p == d.Tick })
}
