package followedlayout

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/lettering"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/routes"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const (
	needs   = "needs"
	aFold   = "fold "
	stateOf = "state of "
	besides = "besides "

	headHeight, pieceHeight = 20.0, 14.0
	theLastStepsHigh        = 330.0
)

type statusColumns struct {
	name, state, first, next, verdict, needed, signIn, needing float64
	rowWide, counts, toApp, toSteps, tick, steps               float64
	lane                                                       float64
	lanes                                                      []string
	inOpened                                                   openedColumns
	inBeside                                                   besideColumns
}

type openedColumns struct{ piece, first, next, verdict float64 }

type besideColumns struct {
	hooks, verdict, status float64
	hooksWord              string
}

type statusLayout struct {
	*layout
	statusColumns
	led       map[string]bool
	stepsOpen bool
	few       bool
	high      float64
	scale     float64
	y         float64
	lasts     []*Evaluator
	mids      map[string]float64
	strips    []strip
}

type strip struct {
	from, to string
	end      at
}

func isAutomation(t *Thing) bool { return t.Kind == "automation" }

func (l *statusLayout) parts(t *Thing) (parts []*Evaluator) {
	for _, e := range t.Evaluators {
		if e.Part != engine.TheStatus && l.led[e.Name] {
			parts = append(parts, e)
		}
	}
	return parts
}

func (l *statusLayout) allParts(of ...*Thing) (parts []*Evaluator) {
	for _, t := range of {
		for _, e := range t.Evaluators {
			if l.led[e.Name] {
				parts = append(parts, e)
			}
		}
	}
	return parts
}

func (l *statusLayout) stateOf(t *Thing, evaluators ...*Evaluator) []string {
	return l.butTheTick(ofState(append(evaluators, t.its(engine.TheStatus))...))
}

func (l *statusLayout) openHeight(t *Thing) float64 {
	height := 32 + float64(len(l.stateOf(t, l.parts(t)...)))*pieceHeight + 16
	for _, is := range l.beside(t) {
		height += 27 + float64(len(l.butTheTick(ofState(l.allParts(is)...))))*pieceHeight
	}
	return height
}

func (l *layout) status() {
	(&statusLayout{layout: l, led: l.end(engine.EndStatus).Led, lasts: l.lastSteps(), mids: map[string]float64{}}).draw()
}

func (l *statusLayout) draw() {
	l.stepsOpen = !l.tall || l.opened.has(lastSteps) && l.opened.row() == ""
	l.few = l.tall && l.stepsOpen
	w := min(l.width, widest)

	in := map[Group][]*Thing{}
	var automations, needed []*Thing
	for _, t := range slices.SortedFunc(slices.Values(l.Things), byKind) {
		switch {
		case t.Key == theApp, isBesideOne(t), t.its(engine.TheStatus) == nil, !l.led[t.its(engine.TheStatus).Name]:
		case isAutomation(t):
			automations = append(automations, t)
		case t.Group == Automations:
			needed = append(needed, t)
		default:
			in[t.Group] = append(in[t.Group], t)
		}
	}
	groups := slices.DeleteFunc([]foldable{{Shared, "Shared"}, {Internal, "Internal"}}, func(g foldable) bool { return len(in[g.group]) == 0 })
	unfolded := func(g foldable) bool { return l.opened.has(theGroup + string(g.group)) }

	open := l.opened.row()
	taken := 0.0
	if t := l.things[open]; t != nil {
		taken = l.openHeight(t) - l.least()
	}
	others := len(in[Remotes]) + len(groups) + 1
	for _, g := range groups {
		if unfolded(g) {
			others += len(in[g.group])
		}
	}
	room := l.height - 8 - taken - 2*headHeight - 8
	slots := max(5, int(room/l.least())-others)
	forAutomations, forNeeded := shared(slots, len(automations), len(needed))
	ones, rest := l.picked(automations, forAutomations, string(Automations), open)
	neededOnes, neededRest := l.picked(needed, forNeeded, needs, open)
	lines := len(ones) + len(neededOnes) + others
	for _, more := range []bool{len(rest) > 0, len(neededRest) > 0, l.fewerIn(string(Automations), automations, forAutomations), l.fewerIn(needs, needed, forNeeded)} {
		if more {
			lines++
		}
	}
	l.high = max(l.least(), min(30, room/float64(lines)))
	if l.scale = 1; l.high <= 23 {
		l.scale = .86
	}
	if !l.few {
		l.lanes = l.lanesOf(neededOnes, neededRest, groups)
	}
	l.columns(w)

	l.y = 2
	l.those("Automations", string(Automations), automations, ones, rest, forAutomations)
	l.y += 4
	l.those("What they need", needs, needed, neededOnes, neededRest, forNeeded)
	l.y += 4
	for _, t := range in[Remotes] {
		l.thing(t)
	}
	for _, g := range groups {
		press, key := l.opened.turned(theGroup+string(g.group)), aFold+string(g.group)
		if !unfolded(g) {
			more := words.Counted(len(in[g.group]), "thing")
			if l.tall {
				more = ""
			}
			l.folded(string(g.group), g.title, more, true, in[g.group], press)
			continue
		}
		l.row(row{key: key, name: g.title, x: 8, y: l.y, width: 200, height: l.high, bold: true, open: true, press: &press})
		l.y += l.high
		for _, t := range in[g.group] {
			l.thing(t)
		}
	}
	l.row(row{key: "tick", name: "The clock's last tick", icon: edge.IconClock, x: 8, y: l.y, width: l.name, height: l.high})
	if !l.few {
		l.disc(mark{FollowedMark: runstatus.FollowedMark{Key: l.Tick, Kind: state, Row: "tick"}, pieces: []string{l.Tick}}, l.state, l.y+l.high/2, 3)
	}
	l.y += l.high

	l.theLastSteps(w)
	l.wire(l.wayInStatus)
	for _, s := range l.strips {
		l.lines = append(l.lines, &line{FollowedLine: runstatus.FollowedLine{From: s.from, To: s.to, Points: routes.Plain(l.named[s.from].right(), s.end)}})
	}
	l.statusHeadings()
	l.drawnWide, l.drawnTo = w, max(l.y+4, 160)
	if l.stepsOpen {
		l.drawnTo = max(l.y+4, 400)
	}
}

func (l *statusLayout) lanesOf(needed, rest []*Thing, groups []foldable) (lanes []string) {
	for _, t := range needed {
		if t.Kind != "sign-in" && l.isNeeded(t) {
			lanes = append(lanes, t.Key)
		}
	}
	if len(rest) > 0 {
		lanes = append(lanes, aFold+needs)
	}
	for _, g := range groups {
		lanes = append(lanes, aFold+string(g.group))
	}
	return lanes
}

type foldable struct {
	group Group
	title string
}

func (l *layout) least() float64 {
	if l.width < 480 {
		return 27
	}
	return 20
}

func (l *layout) fewerIn(which string, all []*Thing, slots int) bool {
	return l.opened.has(allOf+which) && len(all) > slots
}

func (l *statusLayout) isNeeded(t *Thing) bool {
	return slices.ContainsFunc(t.its(engine.TheStatus).HeardBy, func(e *Evaluator) bool { return e.Of != t && e.Of != l.core && l.led[e.Name] })
}

func (l *statusLayout) columns(w float64) {
	more, wide := max(0, w-759), min(30, (w-741)*.15)
	pick := func(few, tall, roomy float64) float64 {
		switch {
		case l.few:
			return few
		case l.tall:
			return tall
		}
		return roomy
	}
	l.steps = pick(min(262, w-99), w-44, w-184-wide)
	l.toSteps = l.steps - pick(82, 38, 80)
	l.toApp = l.toSteps - pick(4, 4, 7)
	l.needing = l.toApp - pick(8, 11, 13)
	l.state = pick(128, 128, 157+more*.12)
	l.first = l.state + pick(26, 26, 66+more*.12)
	forLanes := l.needing - 10 - l.first - pick(0, 52, 100)
	l.lane = min(pick(3.2, 3.2, 4.2), forLanes/float64(max(1, len(l.lanes))))
	l.needed = l.needing - 10 - float64(len(l.lanes))*l.lane
	l.signIn = l.needed - pick(6, 6, 8)
	other := l.needed - pick(13, 13, 16)
	l.verdict = other - pick(15, 15, 27)
	l.next = (l.first+l.verdict)/2 + pick(0, 0, 10)
	l.name = l.state - 10
	l.rowWide = l.needing - pick(16, 8, 8)
	l.counts = l.first + pick(0, 8, 22)
	l.tick = l.toSteps + pick(3, 3, 7)
	is, at := &l.inOpened, &l.inBeside
	if l.tall {
		is.piece, is.verdict, is.next = 168, min(l.needing-40, 290), min(230, l.needing-63)
		is.first = is.next - 4
		at.hooks, at.hooksWord, at.verdict, at.status = is.first-14, "hooks", is.verdict+4, is.verdict+42
		return
	}
	is.piece, is.first, is.next, is.verdict = l.state+13, l.first+12, l.next, l.verdict
	at.hooks, at.hooksWord, at.verdict, at.status = is.first, engine.HowItsHooksGo, is.next+16, l.verdict
}

func (l *statusLayout) statusX(t *Thing) float64 {
	switch {
	case l.few, isAutomation(t):
		return l.needing
	case t.Kind == "plugin", t.Kind == "tool":
		return l.needed
	}
	return l.needed - (l.needed-l.signIn)*2
}

func (l *statusLayout) those(title, which string, all, ones, rest []*Thing, slots int) {
	l.row(row{key: "head of " + which, name: title, more: strconv.Itoa(len(all)), x: 8, y: l.y, width: 200, height: headHeight, bold: true})
	l.y += headHeight
	for _, t := range ones {
		l.thing(t)
	}
	press := l.opened.turned(allOf + which)
	switch {
	case len(rest) > 0:
		l.folded(which, fmt.Sprintf("%d more", len(rest)), theRestSays(rest), false, rest, press)
	case l.fewerIn(which, all, slots):
		l.row(row{key: "fewer " + which, name: "Show fewer", x: 8, y: l.y, width: 160, height: l.high, open: true, press: &press})
		l.y += l.high
	}
}

func (l *statusLayout) thing(t *Thing) {
	if t.Key == l.opened.row() {
		l.openedUp(t)
		return
	}
	middle, parts, beside := l.y+l.high/2, l.parts(t), l.allParts(l.beside(t)...)
	press := l.opened.withRow(t.Key)
	l.row(row{key: t.Key, name: t.Name, icon: t.Icon, x: 8, y: l.y, width: l.rowWide, height: l.high, nameTo: l.name + 4, press: &press})
	if !l.few {
		pieces := l.stateOf(t, append(slices.Clone(parts), beside...)...)
		l.port(mark{FollowedMark: runstatus.FollowedMark{Key: stateOf + t.Key, Row: t.Key, Press: &press, Hint: runstatus.Hint{Label: t.Name, Says: []string{words.Counted(len(pieces), "piece") + " of state"}, Does: "Click to see each"}}}, l.state, middle, l.high*.5, pieces)
		for _, e := range parts {
			x, down := l.placeOf(t, e, len(beside) > 0)
			l.mini(mark{FollowedMark: runstatus.FollowedMark{Row: t.Key, Press: &press}, evaluators: []*Evaluator{e}}, x, middle+down*l.scale, l.scale)
		}
		if len(beside) > 0 {
			var called []string
			for _, is := range l.beside(t) {
				called = append(called, strings.ToLower(is.Called))
			}
			l.mini(mark{FollowedMark: runstatus.FollowedMark{Key: besides + t.Key, Row: t.Key, Press: &press, Hint: runstatus.Hint{Label: "Its " + strings.Join(called, " and "), Says: []string{words.Counted(len(beside), "evaluator")}, Does: "Click to see each"}}, evaluators: beside}, l.next, middle+8.5*l.scale, l.scale)
		}
	}
	l.mids[t.Key] = middle
	l.itsStatus(t, middle, 4.8)
	l.y += l.high
}

func (l *statusLayout) itsStatus(t *Thing, y, radius float64) {
	e := t.its(engine.TheStatus)
	l.disc(mark{FollowedMark: runstatus.FollowedMark{Kind: status, Row: t.Key, Health: e.Health, Opens: t.Opens}, evaluators: []*Evaluator{e}, thing: t}, l.statusX(t), y, radius)
}

func (l *statusLayout) placeOf(t *Thing, e *Evaluator, oneBeside bool) (x, down float64) {
	switch e.Part {
	case engine.HowItsSet, engine.WhatItsFileSays:
		return l.first, -4.5
	case engine.HowItsHooksGo:
		if t.its(engine.HowItsSet) != nil || t.its(engine.WhatItsFileSays) != nil {
			return l.first, 5
		}
		return l.first, 0
	case engine.HowItsRunsGo:
		if oneBeside {
			return l.next, -8.5
		}
		return l.next, -7.5
	case engine.TheVerdict:
		return l.verdict, 0
	}
	return l.next, 0
}

var openedInOrder = []string{engine.HowItsSet, engine.WhatItsFileSays, engine.HowItsRunsGo, engine.WhatElseItKnows, engine.TheVerdict, engine.HowItsHooksGo}

func mean(of []float64) float64 {
	sum := 0.0
	for _, v := range of {
		sum += v
	}
	return sum / float64(len(of))
}

func (l *statusLayout) openedUp(t *Thing) {
	from := l.y
	at := l.inOpened
	placed, heights := map[string]bool{l.Tick: true}, map[*Evaluator][]float64{}
	lay := func(evaluators ...*Evaluator) {
		for _, e := range evaluators {
			for _, p := range e.State {
				if !placed[p] {
					placed[p] = true
					l.piece(p, nil, t.Key, at.piece, l.y+5, 2.6, true)
					heights[e] = append(heights[e], l.y+5)
					l.y += pieceHeight
				}
			}
		}
	}
	parts := l.parts(t)
	slices.SortStableFunc(parts, func(a, b *Evaluator) int {
		return cmp.Compare(placeAmong(openedInOrder, a.Part), placeAmong(openedInOrder, b.Part))
	})
	l.y += 30
	top := l.y
	for _, e := range parts {
		if e.Part != engine.TheVerdict {
			lay(e)
		}
	}
	if e := t.its(engine.TheVerdict); e != nil {
		lay(e)
	}
	lay(t.its(engine.TheStatus))
	middle := top + (l.y-top)/2
	between := middle
	if l.tall {
		middle += 16
		between = middle
		if runs, others := heights[t.its(engine.HowItsRunsGo)], heights[t.its(engine.WhatElseItKnows)]; len(parts) > 4 && len(runs) > 0 && len(others) > 0 {
			between = (mean(runs) + mean(others)) / 2
		}
	}
	last := math.Inf(-1)
	for _, e := range parts {
		x, y := at.first, between
		switch e.Part {
		case engine.HowItsRunsGo, engine.WhatElseItKnows:
			x = at.next
		case engine.TheVerdict:
			x = at.verdict
		}
		if e.Part != engine.TheVerdict {
			y = middle
			if len(heights[e]) > 0 {
				y = mean(heights[e])
			}
			y = max(y, last+27)
			last = y
		}
		l.pill(mark{FollowedMark: runstatus.FollowedMark{Row: t.Key}, evaluators: []*Evaluator{e}}, x, y, e.Part, sized{})
	}
	for _, is := range l.beside(t) {
		l.framed(is, t, lay)
	}
	l.y += 9
	l.mids[t.Key] = middle
	l.itsStatus(t, middle, 6)
	press := l.opened.withRow("")
	l.row(row{key: t.Key, name: t.Name, icon: t.Icon, x: 8, y: from, width: l.needing - 8, height: l.y - from, head: 28, textY: from + 15, size: 12.5, bold: true, open: true, press: &press})
	l.reveal = &runstatus.FollowedSpan{Y: from, Height: l.y - from}
	l.frames = append(l.frames, runstatus.Frame{X: 5, Y: from + 1, Width: l.needing + 2, Height: l.y - from - 3, Radius: 8})
	l.y += 4
}

func (l *layout) piece(piece string, only *Evaluator, in string, x, y, radius float64, before bool) *mark {
	key := piece
	if only != nil {
		key += " for " + only.Name
	}
	is := l.disc(mark{FollowedMark: runstatus.FollowedMark{Key: key, Kind: state, Row: in, Stays: only != nil}, pieces: []string{piece}, onlyFor: only}, x, y, radius)
	text := runstatus.FollowedText{Text: l.Says(piece), X: x + 8, Y: y, Size: smallTextSize, Tone: second, Of: key, Stays: is.Stays}
	if only != nil && thingOf(piece) != only.Of.Key {
		text.Text = cmp.Or(l.Elsewhere[piece], text.Text)
	}
	if before {
		text.X, text.Align = x-8, "right"
	} else {
		text.Text = lettering.Cut(text.Text, text.Size, l.width-text.X-4)
	}
	l.write(text)
	return is
}

func (l *statusLayout) framed(is, in *Thing, lay func(...*Evaluator)) {
	l.y += 13
	from, evaluators := l.y, l.allParts(is)
	l.icon(is.Icon, 23, from+6, 14, in.Key)
	l.write(runstatus.FollowedText{Text: "Its " + strings.ToLower(is.Called), X: 36, Y: from + 6, Size: 11.5, Tone: second, Of: in.Key})
	l.y += 14
	lay(evaluators...)
	middle := from + 14 + (l.y-from-14)/2
	at := l.inBeside
	for _, e := range evaluators {
		m := mark{FollowedMark: runstatus.FollowedMark{Row: in.Key}, evaluators: []*Evaluator{e}}
		switch e.Part {
		case engine.HowItsHooksGo:
			l.pill(m, at.hooks, middle, at.hooksWord, sized{})
		case engine.TheVerdict:
			l.pill(m, at.verdict, middle, e.Part, sized{})
		case engine.TheStatus:
			m.Kind, m.Health, m.thing = status, e.Health, is
			l.disc(m, at.status, middle, 4.2)
		}
	}
	l.frames = append(l.frames, runstatus.Frame{X: 12, Y: from - 6, Width: at.status + 10 - 12, Height: l.y - from + 10, Radius: 8})
}

func (l *statusLayout) folded(which, title, more string, bold bool, list []*Thing, press runstatus.FollowedAsked) {
	key, middle := aFold+which, l.y+l.high/2
	is := row{key: key, name: title, more: more, x: 8, y: l.y, width: l.needing - 8, height: l.high, bold: bold, press: &press, says: []string{words.Counted(len(list), "thing") + ", " + theRestSays(list)}}
	var statuses []*Evaluator
	for _, t := range list {
		statuses = append(statuses, t.its(engine.TheStatus))
	}
	if l.few {
		is.more = ""
		l.disc(mark{FollowedMark: runstatus.FollowedMark{Key: "status of " + key, Kind: status, Row: key, Health: worst(list), Press: &press}, evaluators: statuses, fold: which}, l.needing, middle, 4.8)
	} else {
		left := l.statusesFolded(list, which, middle)
		l.evaluatorsFolded(list, statuses, row{key: key, name: title, press: &press}, which, middle, left)
	}
	l.row(is)
	l.y += l.high
}

func (l *statusLayout) statusesFolded(list []*Thing, which string, middle float64) (left float64) {
	step := 7.0
	if l.high > 23 {
		step = 8
	}
	per, right := max(6, (len(list)+1)/2), l.needed+2
	if which == string(Automations) {
		right = l.needing + 2
	}
	linesOf := func(per int) int { return (len(list) + per - 1) / per }
	for widest := int((right - l.state - 14) / step); per > widest && step > 3; widest = int((right - l.state - 14) / step) {
		if float64(linesOf(widest))*step <= l.high-2 {
			per = widest
			break
		}
		step--
	}
	lines := linesOf(per)
	left = right - float64(min(per, len(list))-1)*step
	for i, t := range list {
		e := t.its(engine.TheStatus)
		x, y := left+float64(i%per)*step, middle+(float64(i/per)-float64(lines-1)/2)*step
		l.disc(mark{FollowedMark: runstatus.FollowedMark{Kind: status, Row: aFold + which, Health: e.Health, Opens: t.Opens}, evaluators: []*Evaluator{e}, thing: t, fold: which}, x, y, step*.38)
	}
	return left
}

func (l *statusLayout) evaluatorsFolded(list []*Thing, statuses []*Evaluator, in row, which string, middle, left float64) {
	var evaluators []*Evaluator
	for _, t := range list {
		evaluators = append(append(evaluators, l.parts(t)...), l.allParts(l.beside(t)...)...)
	}
	hint := runstatus.Hint{Label: in.name, Says: []string{"State of all of them"}, Does: "Click to see each"}
	l.port(mark{FollowedMark: runstatus.FollowedMark{Key: stateOf + in.key, Row: in.key, Press: in.press, Hint: hint}}, l.state, middle, l.high*.5, l.butTheTick(ofState(slices.Concat(evaluators, statuses)...)))
	room := left - 14 - l.state
	if room <= 40 || len(evaluators) == 0 {
		return
	}
	says := words.Counted(len(evaluators), "evaluator")
	if l.tall {
		says = strconv.Itoa(len(evaluators))
	}
	hint.Says = nil
	m := l.pill(mark{FollowedMark: runstatus.FollowedMark{Key: "evaluators of " + in.key, Row: in.key, Press: in.press, Hint: hint}, evaluators: evaluators, fold: which, many: true}, min(l.counts, l.state+room/2+6), middle, says, sized{size: smallTextSize, height: min(18, l.high-3)})
	l.strips = append(l.strips, strip{from: m.Key, to: statuses[0].Name, end: at{X: left - 5, Y: middle}})
}

func (l *statusLayout) theLastSteps(w float64) {
	x, y, radius := l.steps, 34.0, 25.0
	l.stays = max(0, l.y-theLastStepsHigh)
	end := l.end(engine.EndStatus)
	m := mark{FollowedMark: runstatus.FollowedMark{Health: end.Shows.Health, Stays: true, Hint: runstatus.Hint{Label: product.Name, Says: []string{"The app's colour: what you see in the menu bar"}}}}
	if l.tall {
		press := l.opened.turnedLastSteps()
		m.Press, m.Does = &press, "Click to put the last steps away"
		if !l.stepsOpen {
			y, radius = 60, 21
			m.evaluators, m.Says, m.Does = l.lasts, []string{"The app's colour. Its last five steps are folded"}, "Click to see them"
		}
	}
	home := l.circle(m, x, y, radius)
	l.ends[engine.EndStatus] = home.Key
	if !l.stepsOpen {
		for i, text := range lettering.Wrapped(l.Status, smallTextSize, 80) {
			if i < 2 {
				l.write(runstatus.FollowedText{Key: "status " + string(rune('1'+i)), Text: text, X: x, Y: y + 36 + float64(i)*13, Size: smallTextSize, Align: "center", Tone: second, Of: theCircle, Stays: true})
			}
		}
		l.write(runstatus.FollowedText{Text: "5 last steps", X: x, Y: y + 72, Size: smallTextSize, Align: "center", Tone: accent, Of: theCircle, Stays: true})
		return
	}
	y = 92
	tight := l.height < 470
	for _, e := range l.lasts {
		pieces := l.butTheTick(ofState(e))
		l.pill(mark{FollowedMark: runstatus.FollowedMark{Stays: true}, evaluators: []*Evaluator{e}, stacked: true}, x, y, e.Part, sized{least: 58})
		if tight {
			y += 34
			continue
		}
		for i, p := range pieces {
			l.piece(p, e, "", x+13, y+24+float64(i)*pieceHeight, 2.5, false)
		}
		y += max(46, 37+pieceHeight*float64(len(pieces)))
	}
	l.tellsWhoElse()
	if shows := l.holds[end.Shows]; shows != nil {
		l.link(shows, home, end.Shows, func() route {
			return route{points: staying(routes.Plain(at{X: x, Y: shows.Y - 10}, at{X: x, Y: home.Y + radius}), 2)}
		})
	}
	l.write(runstatus.FollowedText{Text: lettering.Cut(product.Name, 13*lettering.Bold, w-x-38), X: x + 34, Y: home.Y - 8, Size: 13, Bold: true, Of: theCircle, Stays: true})
	l.write(runstatus.FollowedText{Key: "status", Text: lettering.Cut(l.Status, 11.5, w-x-38), X: x + 34, Y: home.Y + 9, Size: 11.5, Tone: second, Of: theCircle, Stays: true})
}

type whoElse struct{ key, label, says, to string }

var whoIsTold = map[string]whoElse{
	engine.LogsTheStatus:       {label: "The log", says: "Gets a line when a colour or a problem is different"},
	engine.NotifiesOfTheStatus: {label: "Notifications", says: "Sends one when something turns red, and when it's well again. That starts a change of its own there", to: engine.EndNotifications},
}

func (l *statusLayout) whoElseHears(e *Evaluator) (all []whoElse) {
	for _, reporter := range e.Tells {
		who := whoIsTold[reporter]
		who.key, who.label = reporter, cmp.Or(who.label, words.Capitalize(reporter))
		all = append(all, who)
	}
	for _, by := range e.HeardBy {
		if slices.Contains(l.lasts, by) {
			continue
		}
		who := whoElse{key: by.Name, label: words.Capitalize(by.Part), says: "Listens to this too"}
		for _, end := range l.Ends {
			if end.Shows == by {
				who.label, who.to = graphOf(end.Word).title, end.Word
			}
		}
		all = append(all, who)
	}
	return all
}

func (l *statusLayout) tellsWhoElse() {
	whole := l.holds[l.core.its(engine.WithTheRemotes)]
	if whole == nil {
		return
	}
	each := l.whoElseHears(whole.evaluators[0])
	x, widestWord := whole.X+whole.Width/2+9, 0.0
	for _, who := range each {
		widestWord = max(widestWord, lettering.Width(who.label+" ↗", smallTextSize))
	}
	for i, who := range each {
		m := mark{FollowedMark: runstatus.FollowedMark{Key: "told: " + who.key, Kind: told, Stays: true, Hint: runstatus.Hint{Label: who.label, Says: []string{who.says}}}}
		if who.to != "" {
			to := l.to(who.to)
			m.Press, m.Does, m.Leads = &to, "Click for its graph", []string{engine.EndStatus, who.to}
		}
		if c := l.causedBy(l.shown); c != nil && c.Through[who.to] {
			m.Ran = "Sent one for the change shown, at " + c.At
		}
		fromMiddle := float64(i) - float64(len(each)-1)/2
		down, right := fromMiddle*10, 7.0
		if !l.tall {
			down, right = (fromMiddle-.45)*17, min(14, l.width-x-8-widestWord-4)
			text := runstatus.FollowedText{Text: who.label + " ↗", X: x + right + 8, Y: whole.Y + down, Size: smallTextSize, Tone: accent, Of: m.Key, Stays: true}
			if who.to == "" {
				text.Text, text.Tone = words.Uncapitalize(who.label), second
			}
			l.write(text)
		}
		is := l.disc(m, x+right, whole.Y+down, 3)
		l.link(whole, is, whole.evaluators[0], func() route {
			return route{points: staying(straight(whole.right(), at{X: is.X - 4, Y: is.Y}), 2), after: true}
		})
	}
}

func (l *statusLayout) wayInStatus(from, to *mark, e, _ *Evaluator) route {
	out, in, home := from.right(), to.left(), to.Key == theCircle
	bus := l.state + 9
	switch {
	case from.Key == l.Tick && (to.stacked || home):
		return route{points: staying(along(8, out, l.tick, in), 2), faint: true}
	case from.Key == l.Tick:
		y := to.Y
		if port := l.named[stateOf+to.Row]; to.fold == "" && port != nil {
			y = port.Y
		}
		l.joint(bus, y)
		start := along(5, out, bus, at{X: bus + 10, Y: y})
		return route{points: append(start, routes.Curve(at{X: bus + 10, Y: y}, in)[1]), faint: true}
	case to.stacked && from.Kind == state:
		return route{points: staying(routes.Plain(at{X: from.X, Y: from.Y}, at{X: from.X, Y: to.Y + 11}), 2)}
	case to.stacked && from.stacked:
		return route{points: staying(routes.Plain(at{X: from.X, Y: from.Y - 10}, at{X: to.X, Y: to.Y + 10}), 2)}
	case to.stacked, home:
		x := l.toSteps
		if e == l.core.its(engine.TheStatus) {
			x = l.toApp
		}
		if from.fold == "" {
			l.joint(x, from.Y)
		}
		return route{points: staying(along(6, out, x, in), 2)}
	case from.Kind == status:
		return l.fromAStatus(from, to, out, in)
	}
	return route{points: straight(out, in), faint: from.Kind == state, unseen: to.fold != "" || from.Width < 4 && from.Height > from.Width && to.Kind == status}
}

func (l *statusLayout) fromAStatus(from, to *mark, out, in at) route {
	switch {
	case l.few:
		return route{points: routes.Plain(out, in), unseen: true}
	case from.thing != nil && isBesideOne(from.thing):
		return route{points: routes.Curve(out, in)}
	case from.fold != "" && from.fold == to.fold, to.Kind == evaluator:
		return route{points: routes.Curve(out, in), unseen: true}
	}
	lane, x := aFold+from.fold, l.needed+8
	if from.fold == "" {
		lane = from.thing.Key
	}
	if from.fold == "" && from.thing.Kind == "sign-in" {
		x = l.signIn
	} else {
		x += float64(max(0, slices.Index(l.lanes, lane))) * l.lane
	}
	if to.fold != "" {
		return route{points: along(4, out, x, in), unseen: true}
	}
	l.joint(x, to.Y)
	return route{points: along(min(5, l.high/3), out, x, in)}
}

func (l *statusLayout) statusHeadings() {
	if l.few {
		l.heading("Status", "", l.needing-4, nil)
		l.heading("The last steps", "", l.steps, nil)
		return
	}
	stateX, evaluatorsX := l.state-40, (l.first+l.next)/2
	if l.tall {
		stateX, evaluatorsX = l.state-8, evaluatorsX+16
	}
	l.heading("State", "what the app knows", stateX, nil)
	l.heading("Evaluators", "each works out one thing", evaluatorsX, nil)
	if !l.tall {
		l.heading("Verdict", "on its own", l.verdict, nil)
	}
	l.heading("Status", "with its needs", l.needing-4, nil)
}
