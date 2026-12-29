package evaluatorlayout

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/lettering"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/tenths"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Drawing struct {
	App      App
	Groups   []Group
	Clock    Clock
	Open     string
	Tall     bool
	Headings Headings
}

type App struct {
	Thing
	Summary string
	Shows   *Evaluator
	Ends    []End
}

type End struct {
	Key, Name string
	Hears     *Evaluator
}

type Clock struct{ Tick, Name, Icon string }

type Headings struct{ State, Evaluators, Verdict, Status runstatus.Column }

type Group struct {
	Word, Title, Things, Evaluators string
	Closed                          bool
	Each                            []*Thing
}

type Thing struct {
	Key, Name, Icon string
	Rank            Rank
	Evaluators      []*Evaluator
}

type Rank int

const (
	NeededByMany Rank = iota
	NeededBesides
	NeededNext
	Needing
)

type Evaluator struct {
	Key, Name string
	Of        string
	Place     Place
	Step      int
	State     []Piece
	Hears     []*Evaluator
}

type Piece struct{ Key, Name string }

type Place int

const (
	First Place = iota
	Second
	Verdict
	Status
)

const (
	manyThings = 40

	arrowX, groupNameX, thingArrowX, iconX, nameX = 11.0, 21.0, 24.0, 37.0, 51.0
	stateX, firstX, secondX, verdictX             = 218.0, 312.0, 434.0, 530.0
	foldX, statusX, besideX, nextX                = 372.0, 576.0, 586.0, 598.0
	busGap, busPitch                              = 12.0, 7.0

	top, tallTop            = 6.0, 118.0
	discY, discSize, stackY = 38.0, 54.0, 102.0
	stackHeight, stackPitch = 22.0, 44.0
	stackPiecePitch         = 13.0
	endX, endRoom           = 116.0, 90.0

	openHead, piecePitch, evaluatorPitch = 30.0, 13.5, 26.0
	frameLeft, frameRadius               = 14.0, 9.0

	pieceSize, stackPieceSize, evaluatorSize = 11.0, 10.5, 11.5
	evaluatorHeight, evaluatorRoom           = 20.0, 18.0
	appNameSize, summaryRoom, summaryLines   = 13.0, 158.0, 3
	summaryPitch                             = 15.0

	wordsFrom = 0.5
	away      = 2.8
)

type sizes struct {
	row, spread, name, groupName, icon, arrow         float64
	smallWidth, smallHeight, bar, status, groupRow    float64
	betweenGroups, betweenRanks, foldPitch, foldTitle float64
}

func sizesFor(many, tall bool) sizes {
	s := sizes{row: 24, spread: 1, name: 12.5, groupName: 12.5, icon: 13, arrow: 7, smallWidth: 14, smallHeight: 6.4, bar: 12, status: 10, groupRow: 20, betweenGroups: 9, betweenRanks: 8, foldPitch: 10, foldTitle: evaluatorHeight}
	if many {
		s = sizes{row: 15, spread: .62, name: 11, groupName: 10.5, icon: 10, arrow: 6, smallWidth: 11.2, smallHeight: 4.4, bar: 7.5, status: 7.2, groupRow: 14, betweenGroups: 6, betweenRanks: 5, foldPitch: 8, foldTitle: 15}
	}
	if tall {
		s.row, s.spread, s.smallWidth, s.smallHeight, s.bar, s.status, s.groupRow = 86, 1.7, 23.8, 11, 20, 18, 58
		if many {
			s.row = 74
		}
	}
	return s
}

type Laid struct {
	runstatus.Evaluators
	Width, Height float64
	Statuses      map[string]runstatus.Mark
	along         map[[2]string][]int
	standsFor     map[string]string
	evaluators    []*Evaluator
	shows         *Evaluator
	appKey        string
	ends          []End
	lengths       []float64
}

type layout struct {
	*Drawing
	*Laid
	sizes
	marks   map[string]runstatus.Mark
	between map[[2]string]int
	folded  map[string]string
	open    map[string]bool
	stacked map[string]bool
	appX    float64
	y       float64
}

func Draw(d *Drawing) *Laid {
	things := 0
	for _, g := range d.Groups {
		things += len(g.Each)
	}
	l := &layout{Drawing: d, sizes: sizesFor(things > manyThings, d.Tall), marks: map[string]runstatus.Mark{}, between: map[[2]string]int{}, folded: map[string]string{}, open: map[string]bool{}, stacked: map[string]bool{}, y: top,
		Laid: &Laid{Statuses: map[string]runstatus.Mark{}, along: map[[2]string][]int{}, standsFor: map[string]string{}, shows: d.App.Shows, appKey: d.App.Key, ends: d.App.Ends}}
	l.WordsFrom = wordsFrom
	if d.Tall {
		l.y = tallTop
	}
	buses := l.buses()
	l.appX = nextX + busGap + float64(len(buses))*busPitch + 6
	for _, g := range d.Groups {
		if g.Closed {
			l.foldedGroup(g)
		} else {
			l.openGroup(g)
		}
		l.y += l.betweenGroups
	}
	l.clock()
	bottom := l.app()
	slices.SortStableFunc(l.evaluators, func(a, b *Evaluator) int { return cmp.Compare(a.Step, b.Step) })
	l.lines(buses)
	l.joins()
	for _, h := range []struct {
		runstatus.Column
		x float64
	}{{d.Headings.State, stateX - 26}, {d.Headings.Evaluators, (firstX + secondX) / 2}, {d.Headings.Verdict, verdictX}, {d.Headings.Status, l.appX - 4}} {
		h.X = h.x
		l.Columns = append(l.Columns, h.Column)
	}
	l.Width, l.Height = tenths.Of(l.stackX()+endX+endRoom), tenths.Of(max(l.y+4, bottom))
	return l.Laid
}

func (l *layout) stackX() float64 { return l.appX + 24 + 8 + 112 }

func (l *layout) mark(key, group string, x, y, width, height float64) runstatus.Mark {
	m := runstatus.Mark{Key: key, Group: group, X: tenths.Of(x), Y: tenths.Of(y), Width: tenths.Of(width), Height: tenths.Of(height)}
	l.marks[key] = m
	return m
}

func (l *layout) evaluator(e *Evaluator, group string, x, y float64, named bool) {
	l.evaluators = append(l.evaluators, e)
	width, height := l.smallWidth, l.smallHeight
	if named {
		width, height = lettering.Width(e.Name, evaluatorSize)+evaluatorRoom, evaluatorHeight
	}
	m := l.mark(e.Key, group, x, y, width, height)
	if named {
		m.Words = centred(e.Name, x, y, evaluatorSize)
	}
	l.Each = append(l.Each, m)
}

func (l *layout) status(t *Thing, group string, x, y, size float64) {
	for _, e := range t.Evaluators {
		if e.Place == Status {
			l.evaluators = append(l.evaluators, e)
			l.standsFor[e.Key] = t.Key
			l.Statuses[t.Key] = l.mark(t.Key, group, x, y, size, size)
		}
	}
}

func (t *Thing) statusX(appX float64) float64 {
	switch t.Rank {
	case Needing:
		return appX
	case NeededNext:
		return nextX
	}
	return statusX
}

func (t *Thing) inPlace(at Place) []*Evaluator {
	return slices.DeleteFunc(slices.Clone(t.Evaluators), func(e *Evaluator) bool { return e.Place != at })
}

func barOf(key string) string { return "state of " + key }

func foldOf(word string) string { return "evaluators of " + word }

func (l *layout) openGroup(g Group) {
	l.row(runstatus.Row{Key: "group:" + g.Word, Group: g.Word, Press: &runstatus.Press{Flag: "hide", Word: g.Word}}, l.groupRow,
		l.title(g.Title, "", "", l.y+l.groupRow/2, l.y, true, true))
	l.y += l.groupRow
	for i, t := range g.Each {
		if i > 0 && (g.Each[i-1].Rank == Needing) != (t.Rank == Needing) {
			l.y += l.betweenRanks
		}
		if t.Key == l.Open {
			l.openThing(t, g.Word)
		} else {
			l.closedThing(t, g.Word)
		}
	}
}

func (l *layout) closedThing(t *Thing, group string) {
	y := l.y + l.sizes.row/2
	l.row(runstatus.Row{Key: t.Key, Group: group, Press: &runstatus.Press{Flag: "open", Word: t.Key}}, l.sizes.row, l.title(t.Name, "", t.Icon, y, y-13*away, false, false))
	l.State = append(l.State, l.mark(barOf(t.Key), group, stateX, y, 3, l.bar))
	for _, column := range []struct {
		at               Place
		x, middle, pitch float64
	}{{First, firstX, 0, 9.5}, {Second, secondX, -4.5, 8}, {Verdict, verdictX, 0, 8}} {
		each := t.inPlace(column.at)
		for i, e := range each {
			l.evaluator(e, group, column.x, y+l.spread*(column.middle+(float64(i)-float64(len(each)-1)/2)*column.pitch), false)
		}
	}
	l.status(t, group, t.statusX(l.appX), y, l.sizes.status)
	l.y += l.sizes.row
}

func (l *layout) openThing(t *Thing, group string) {
	from := l.y
	l.y += openHead
	l.open[t.Key] = true
	heard, last := map[string][]float64{}, l.y+4
	for _, e := range t.Evaluators {
		for _, p := range e.State {
			key := l.listedAs(e, p)
			if _, listed := l.marks[key]; listed {
				continue
			}
			last = l.y + 4
			m := l.mark(key, group, stateX, last, 5.2, 5.2)
			m.Words = &runstatus.Text{Text: lettering.Shortened(p.Name, pieceSize, stateX-iconX), X: stateX - 9, Y: m.Y, Size: pieceSize, Align: "right"}
			l.State = append(l.State, m)
			heard[e.Key] = append(heard[e.Key], last)
			l.y += piecePitch
		}
	}
	middle, above := (from+openHead+4+last)/2, math.Inf(-1)
	for _, e := range t.Evaluators {
		x := map[Place]float64{First: firstX, Second: secondX, Verdict: verdictX}[e.Place]
		switch e.Place {
		case Status:
			l.status(t, group, t.statusX(l.appX), middle, max(l.sizes.status, 12))
		case Verdict:
			l.evaluator(e, group, x, middle, true)
		default:
			y := middle
			if by := heard[e.Key]; len(by) > 0 {
				y = (by[0] + by[len(by)-1]) / 2
			}
			above = max(y, above+evaluatorPitch)
			l.evaluator(e, group, x, above, true)
		}
	}
	l.y = max(l.y, above+evaluatorHeight/2) + 8
	height := l.y - from
	l.y = from
	l.row(runstatus.Row{Key: t.Key, Group: group, Press: &runstatus.Press{Flag: "open"},
		Frame: &runstatus.Frame{X: frameLeft, Y: tenths.Of(from + 2), Width: tenths.Of(l.appX + 12 - frameLeft), Height: tenths.Of(height - 4), Radius: frameRadius}},
		height, l.title(t.Name, "", t.Icon, from+17, from+17, false, true))
	l.y += height
}

func (l *layout) listedAs(e *Evaluator, p Piece) string {
	if p.Key == l.Clock.Tick {
		return p.Key + heardBy + e.Of
	}
	return p.Key
}

func (l *layout) foldedGroup(g Group) {
	perLine := min(len(g.Each), max(6, (len(g.Each)+4)/5))
	lines := (len(g.Each) + perLine - 1) / perLine
	height := max(l.sizes.row, float64(lines)*l.foldPitch+8)
	y, first := l.y+height/2, nextX+2-float64(perLine-1)*l.foldPitch
	l.row(runstatus.Row{Key: "group:" + g.Word, Group: g.Word, Press: &runstatus.Press{Flag: "show", Word: g.Word}}, height, l.title(g.Title, g.Things, "", y, y-13*away, true, false))
	fold := foldOf(g.Word)
	l.State = append(l.State, l.mark(barOf(fold), g.Word, stateX, y, 3, l.bar))
	m := l.mark(fold, g.Word, foldX, y, lettering.Width(g.Evaluators, evaluatorSize)+evaluatorRoom, l.foldTitle)
	m.Words = centred(g.Evaluators, foldX, y, evaluatorSize)
	l.Each = append(l.Each, m)
	for i, t := range g.Each {
		l.folded[t.Key] = g.Word
		for _, e := range t.Evaluators {
			if e.Place != Status {
				l.evaluators = append(l.evaluators, e)
				l.standsFor[e.Key] = fold
			}
		}
		l.status(t, g.Word, first+float64(i%perLine)*l.foldPitch, y+(float64(i/perLine)-float64(lines-1)/2)*l.foldPitch, 6.4)
	}
	l.y += height
}

func (l *layout) clock() {
	y := l.y + l.sizes.row/2
	l.row(runstatus.Row{Key: l.Clock.Tick}, l.sizes.row, l.title(l.Clock.Name, "", l.Clock.Icon, y, y-13*away, true, false))
	l.State = append(l.State, l.mark(l.Clock.Tick, "", stateX, y, 6.4, 6.4))
	l.y += l.sizes.row
}

func (l *layout) row(r runstatus.Row, height float64, title runstatus.Title) {
	r.Y, r.Width, r.Height, r.Title = tenths.Of(l.y), tenths.Of(l.appX+12), tenths.Of(height), title
	l.Rows = append(l.Rows, r)
}

func (l *layout) title(name, more, icon string, y, awayY float64, ofMany, open bool) runstatus.Title {
	x, size, arrowAt, awayX := nameX, l.name, thingArrowX, 28.0
	if ofMany {
		x, size, arrowAt, awayX = groupNameX, l.groupName, arrowX, 14.0
	}
	iconAt, awayIcon := iconX, 18.0
	var says runstatus.Title
	if ofMany && icon != "" {
		iconAt, awayIcon = arrowX, 6
	} else {
		says.Arrow = &runstatus.Arrow{X: arrowAt, Y: tenths.Of(y), Size: l.arrow, Open: open}
	}
	if icon != "" {
		says.Icon = &runstatus.Icon{Name: icon, X: iconAt, Y: tenths.Of(y), Size: l.icon}
	}
	bold := ofMany && icon == "" || open
	short := lettering.Shortened(name, size, stateX-x-14)
	says.Words = words(short, more, x, y, size, bold)
	if l.Tall {
		says.Away = &runstatus.Title{Words: words(name, more, awayX*away, awayY, pieceSize*away, bold)}
		if says.Arrow != nil && ofMany {
			says.Away.Arrow = &runstatus.Arrow{X: tenths.Of(6 * away), Y: tenths.Of(awayY), Size: tenths.Of(7 * away), Open: open}
		}
		if icon != "" {
			says.Away.Icon = &runstatus.Icon{Name: icon, X: tenths.Of(awayIcon * away), Y: tenths.Of(awayY), Size: tenths.Of(pieceSize * away)}
		}
	}
	return says
}

func words(name, more string, x, y, size float64, bold bool) []runstatus.Text {
	written := []runstatus.Text{{Text: name, X: tenths.Of(x), Y: tenths.Of(y), Size: tenths.Of(size), Bold: bold}}
	if more != "" {
		written = append(written, runstatus.Text{Text: more, X: tenths.Of(x + lettering.Width(name, size)*lettering.Bold + size*.7), Y: tenths.Of(y), Size: tenths.Of(size), Faint: true})
	}
	return written
}

func centred(text string, x, y, size float64) *runstatus.Text {
	return &runstatus.Text{Text: text, X: tenths.Of(x), Y: tenths.Of(y), Size: size, Align: "center"}
}

func (l *layout) app() (bottom float64) {
	x, y := l.stackX(), stackY
	l.Statuses[l.App.Key] = l.mark(l.App.Key, "", x, discY, discSize, discSize)
	for _, e := range slices.SortedStableFunc(slices.Values(l.App.Evaluators), func(a, b *Evaluator) int { return cmp.Compare(b.Step, a.Step) }) {
		l.stacked[e.Key] = true
		l.evaluators = append(l.evaluators, e)
		m := l.mark(e.Key, "", x, y, max(lettering.Width(e.Name, evaluatorSize)+evaluatorRoom, 62), stackHeight)
		m.Words = centred(e.Name, x, y, evaluatorSize)
		l.Each = append(l.Each, m)
		pieceY := y + 24
		for _, p := range e.State {
			if p.Key == l.Clock.Tick {
				continue
			}
			m := l.mark(p.Key+heardBy+e.Key, "", x+14, pieceY, 4.8, 4.8)
			m.Words = &runstatus.Text{Text: p.Name, X: tenths.Of(x + 22), Y: m.Y, Size: stackPieceSize}
			l.State = append(l.State, m)
			pieceY += stackPiecePitch
		}
		y += max(stackPitch, pieceY-y+stackPiecePitch)
	}
	for i, end := range l.App.Ends {
		at := l.marks[end.Hears.Key].Y + (float64(i)-float64(len(l.App.Ends)-1)/2)*18
		m := l.mark(end.Key, "", x+endX, at, 6, 6)
		m.Words = &runstatus.Text{Text: end.Name, X: tenths.Of(x + endX + 9), Y: m.Y, Size: pieceSize}
		l.Ends = append(l.Ends, m)
	}
	l.head(x)
	return y
}

const heardBy = ", heard by "

func PieceOf(mark string) (piece, by string) {
	piece, by, _ = strings.Cut(mark, heardBy)
	return piece, by
}

func BarOver(mark string) (key string, isBar bool) { return strings.CutPrefix(mark, barOf("")) }

func (l *layout) head(x float64) {
	says := lettering.Wrapped(l.App.Summary, evaluatorSize, summaryRoom)
	if len(says) > summaryLines {
		says = append(says[:summaryLines-1:summaryLines-1], lettering.Cut(says[summaryLines-1]+"…", evaluatorSize, summaryRoom))
	}
	left, y := tenths.Of(x+46), discY-8*float64(len(says))
	l.Head.Words = []runstatus.Text{{Text: l.App.Name, X: left, Y: tenths.Of(y), Size: appNameSize, Bold: true}}
	for i, line := range says {
		l.Head.Words = append(l.Head.Words, runstatus.Text{Text: line, X: left, Y: tenths.Of(y + 17 + float64(i)*summaryPitch), Size: evaluatorSize, Faint: true})
	}
	if l.Tall {
		l.Head.Away = &runstatus.Title{Words: []runstatus.Text{
			{Text: l.App.Name, Y: tenths.Of(discY - 16*away + 20), Size: tenths.Of(15 * away), Bold: true},
			{Text: lettering.Cut(l.App.Summary, 12*away, x-discSize/2-26), Y: tenths.Of(discY + 2*away + 20), Size: tenths.Of(12 * away), Faint: true},
		}}
	}
}
