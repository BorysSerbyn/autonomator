package followedlayout

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/lettering"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/routes"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const (
	listStarts     = 30.0
	mostOfARemote  = 2
	workedOutThere = "Worked out in Status"
	seeHowThere    = "Click to see how"
)

type listColumns struct {
	listX, listWide, listPad, bar, barWide, barText    float64
	toRow, state, statuses, statusRadius, itself, name float64
	dayPill, rowsPill, signIn                          float64
	needsHead, neededRadius, neededScale, lanes        float64
	dayWord                                            string
	names                                              bool
}

type listItem struct {
	key, name, says string
	health          runstatus.Health
	dot             bool
	y, height       float64
	by              []*Evaluator
	pieces          []string
}

type listLayout struct {
	*layout
	listColumns
	word        string
	title       string
	automations bool
	streams     bool
	hearsWhy    string
	seen        []Row
	high        float64
	scale       float64
	y           float64
	starting    []string
	others      []*Evaluator
	items       []listItem
	bars        *mark
}

func (l *layout) list(word, title, which string, seen []Row) {
	why := map[string]string{engine.EndStreams: "So a stream's row can say which " + edge.Nouns + " listen", engine.EndProviders: "So a provider's row can say which " + edge.Nouns + " use it"}
	(&listLayout{layout: l, word: word, title: title, automations: word == engine.EndAutomations, streams: word == engine.EndStreams, hearsWhy: why[word], seen: seen, y: listStarts}).draw(which)
}

func (l *listLayout) draw(which string) {
	word, seen := l.word, l.seen
	var listed, helpers []*Thing
	for _, r := range seen {
		if r.By != nil && r.Remote == "" {
			listed = append(listed, r.By.Of)
		}
	}
	if led := l.end(word).Led; l.automations {
		for _, t := range slices.SortedFunc(slices.Values(l.Things), byKind) {
			if e := t.its(engine.WhatItSays); e != nil && led[e.Name] && !isAutomation(t) {
				helpers = append(helpers, t)
			}
		}
	}
	for _, t := range slices.Concat(listed, helpers) {
		l.starting = append(l.starting, ofState(t.its(engine.ItsRow), t.its(engine.WhatItSays))...)
	}
	l.starting = slices.DeleteFunc(l.starting, func(p string) bool { return thingOf(p) != theApp })
	slices.Sort(l.starting)
	l.starting = slices.Compact(l.starting)
	l.others = slices.DeleteFunc(slices.Clone(l.end(word).Shows.Hears), func(e *Evaluator) bool { return e.Part == engine.ItsRow || e == l.day })
	remotes := l.ofRemotes()
	fixed := 2 + len(l.others)
	if len(l.starting) > 0 {
		fixed++
	}
	if l.automations && len(helpers) > 0 || l.hearsWhy != "" {
		fixed++
	}
	for _, r := range remotes {
		fixed += len(r)
	}
	open, taken, opened := l.opened.row(), 0.0, 0.0
	if l.tall {
		open = ""
	}
	if t := l.things[open]; t != nil && t.its(engine.ItsRow) != nil {
		opened = l.openHeight(t)
		taken = opened - l.least()
	}
	room := l.height - 40
	slots, forHelpers := max(4, int((room-taken)/l.least())-fixed), 0
	if l.automations {
		slots, forHelpers = shared(slots, len(listed), len(helpers))
	}
	rows, rest := l.picked(listed, slots, which, open)
	own, ownRest := l.picked(helpers, forHelpers, needs, "")
	lines, most := len(rows)+len(own)+fixed, 34.0
	for _, more := range []bool{len(rest) > 0, len(ownRest) > 0, l.fewerIn(which, listed, slots)} {
		if more {
			lines++
		}
	}
	if l.automations {
		most = 32
	}
	l.high = max(l.least(), min(most, (room-taken)/float64(max(1, lines))))
	each := l.high
	if !l.automations {
		each = min(62, max(l.high, (room-float64(fixed)*l.high)/float64(max(1, len(rows)))))
	}
	switch l.scale = 1.1; {
	case l.tall:
		l.scale = 1
	case l.high <= 23:
		l.scale = .9
	}
	lanes := len(own)
	if len(ownRest) > 0 {
		lanes++
	}
	l.columns(lanes)

	for _, t := range rows {
		if t.Key == open {
			l.itsLine(t, opened, true)
		} else {
			l.itsLine(t, each, false)
		}
	}
	press := l.opened.turned(allOf + which)
	switch {
	case len(rest) > 0:
		l.theRest(rest, press)
	case l.fewerIn(which, listed, slots):
		if l.label(row{key: "fewer " + which, name: "Show fewer", open: true, press: &press}); !l.names {
			l.write(runstatus.FollowedText{Text: "Show fewer", X: l.width - 12, Y: l.y + l.high/2, Align: "right", Tone: accent, Of: "fewer " + which})
		}
		l.y += l.high
	}
	if l.hearsWhy != "" {
		l.rowsOfAutomations()
	}
	for _, r := range remotes {
		l.ofARemote(r)
	}
	listEnd := l.y + 4
	l.fromTheApp()
	l.bars = l.put(mark{FollowedMark: runstatus.FollowedMark{Key: l.end(word).Shows.Name, Kind: evaluator, Down: true, X: l.bar, Y: (listStarts - 3 + l.y) / 2, Width: l.barWide, Height: l.y - listStarts + 5, Radius: rounded(9),
		Hint: runstatus.Hint{Label: l.end(word).Shows.Part, Says: []string{"Puts all the rows together in one list"}}}, evaluators: []*Evaluator{l.end(word).Shows}})
	if l.bars.Height > 90 {
		l.write(runstatus.FollowedText{Text: l.bars.evaluators[0].Part, X: l.bar, Y: l.bars.Y, Size: l.barText, Align: "center", Upright: true, Of: l.bars.Key})
	}
	if len(helpers) > 0 {
		l.whatTheyNeed(own, ownRest)
	}
	if len(l.starting) > 0 {
		l.whetherItStarted()
	}
	l.wire(l.wayInAList)
	l.theList(listEnd)
	l.listHeadings()
	l.drawnWide, l.drawnTo = min(l.width, widest), l.y+4
}

func (l *listLayout) ofRemotes() (remotes [][]Row) {
	for _, t := range l.Things {
		if t.Kind != "remote" {
			continue
		}
		var its []Row
		for _, r := range l.seen {
			if r.Remote == t.Name {
				its = append(its, r)
			}
		}
		if len(its) == 0 {
			its = []Row{{Name: t.Name + "'s", Says: "None", Remote: t.Name}}
		}
		if len(its) > mostOfARemote {
			more := Row{Name: fmt.Sprintf("%s: %d more", t.Name, len(its)-1), Says: "All good", Remote: t.Name, Health: runstatus.HealthOK}
			bad := 0
			for _, r := range its[1:] {
				if isBad(r.Health) {
					bad++
				}
				if slices.Index(healthsByWorst, r.Health) > slices.Index(healthsByWorst, more.Health) {
					more.Health = r.Health
				}
			}
			if bad > 0 {
				more.Says = words.Capitalize(needMe(bad))
			}
			its = []Row{its[0], more}
		}
		remotes = append(remotes, its)
	}
	return remotes
}

func (l *listLayout) columns(lanes int) {
	w := min(l.width, widest)
	each, x := float64(lanes), &l.listColumns
	if l.tall {
		x.lanes = min(4, (w-288)/max(1, each))
		x.itself, x.listWide = 49, w-130
		if l.automations {
			x.itself, x.listWide = 45, w-98-each*x.lanes
		}
		x.listX, x.listPad = w-8-x.listWide, 10
		x.bar, x.barWide, x.barText = x.listX-17, 15, smallTextSize
		x.toRow, x.state, x.statuses, x.statusRadius = x.bar-21, 23, 23, 4.6
		x.dayPill, x.dayWord, x.rowsPill = x.itself+13, "day", x.itself
		x.needsHead, x.signIn, x.neededRadius, x.neededScale = 8, x.itself-9, 4.2, .8
		return
	}
	x.names = true
	x.listWide, x.state, x.statuses = min(380, 300+(w-759)*.3), 138, 168
	x.listX, x.listPad = w-8-x.listWide, 14
	x.bar, x.barWide, x.barText = x.listX-30, 20, textSize
	x.toRow, x.itself = x.bar-34, x.statuses+92
	if l.automations {
		x.toRow, x.statuses = x.bar-38, 172
		x.lanes = min(5.5, (x.toRow-x.statuses-100)/max(1, each))
		x.itself = x.toRow - 42 - each*x.lanes
	}
	x.statusRadius, x.name = 5, x.state-12
	x.dayPill, x.dayWord, x.rowsPill = x.statuses+52, l.day.Part, x.itself-14
	x.needsHead, x.signIn, x.neededRadius, x.neededScale = 23, x.itself-24, 4.6, l.scale
}

func (l *listLayout) label(r row) {
	if !l.names {
		return
	}
	r.x, r.y = 8, l.y
	if r.height == 0 {
		r.height = l.high
	}
	if r.width == 0 {
		r.width = l.name + 6
	}
	if r.nameTo == 0 {
		r.nameTo = l.name + 4
	}
	l.row(r)
}

func (l *listLayout) stateHeard(evaluators ...*Evaluator) []string {
	return slices.DeleteFunc(ofState(evaluators...), func(p string) bool { return slices.Contains(l.starting, p) })
}

func (l *listLayout) stateIn(key, label string, y float64, pieces []string, says string, press *runstatus.FollowedAsked) {
	if len(pieces) == 0 {
		return
	}
	hint := runstatus.Hint{Label: label, Says: []string{says}}
	if press != nil {
		hint.Does = "Click to see each"
	}
	l.port(mark{FollowedMark: runstatus.FollowedMark{Key: stateOf + key, Row: key, Press: press, Hint: hint}}, l.state, y, l.high*.5, pieces)
}

func (l *layout) statusElsewhere(t *Thing, x, y, radius float64) {
	e, press := t.its(engine.TheStatus), l.opened.toStatusOf(t)
	l.disc(mark{FollowedMark: runstatus.FollowedMark{Kind: status, Row: t.Key, Dashed: true, Health: e.Health, Press: &press,
		Hint: runstatus.Hint{Label: t.Name + ": status", Says: []string{workedOutThere}, Does: seeHowThere}}, evaluators: []*Evaluator{e}, thing: t, inFull: engine.EndStatus}, x, y, radius)
}

func (l *listLayout) stateOf(t *Thing) []string {
	if !l.streams {
		return l.stateHeard(t.its(engine.ItsRow))
	}
	return l.stateHeard(t.its(engine.ItsRow), t.its(engine.WhatItSays))
}

func (l *listLayout) openHeight(t *Thing) float64 {
	return 72 + float64(len(l.stateOf(t)))*pieceHeight
}

func (l *listLayout) itsLine(t *Thing, height float64, open bool) {
	middle, itsRow, itself, file := l.y+height/2, t.its(engine.ItsRow), t.its(engine.WhatItSays), t.its(engine.WhatItsFileSays)
	press, pieces := l.opened.withRow(t.Key), l.stateOf(t)
	line := row{key: t.Key, name: t.Name, icon: t.Icon, height: height, width: l.toRow, press: &press, textY: middle}
	if open {
		middle, press = l.y+46, l.opened.withRow("")
		line.textY, line.open, line.bold, line.size, line.head = l.y+14, true, true, 12.5, 28
		line.nameTo = l.toRow
		l.reveal = &runstatus.FollowedSpan{Y: l.y, Height: height}
	}
	l.label(line)
	l.statusElsewhere(t, l.statuses, middle, l.statusRadius)
	switch {
	case open:
		for i, p := range pieces {
			l.piece(p, nil, t.Key, l.state+20, middle+20+float64(i)*pieceHeight, 2.6, true)
		}
		l.write(runstatus.FollowedText{Text: "its status ↗", X: l.statuses - 12, Y: middle, Size: smallTextSize, Align: "right", Tone: second, Of: t.Key})
	case l.names:
		l.stateIn(t.Key, t.Name, middle, pieces, words.Counted(len(pieces), "piece")+" of state", &press)
	}
	if l.streams {
		l.whatAStreamSays(t, file, itself, middle, min(14, height*.27))
	}
	m := mark{FollowedMark: runstatus.FollowedMark{Row: t.Key}, evaluators: []*Evaluator{itsRow}}
	if open {
		l.pill(m, l.toRow, middle, itsRow.Part, sized{})
	} else {
		l.mini(m, l.toRow, middle, l.scale)
	}
	seen := l.seen[slices.IndexFunc(l.seen, func(r Row) bool { return r.By == itsRow })]
	if open {
		height = 32
	}
	l.items = append(l.items, listItem{key: t.Key, name: seen.Name, says: seen.Says, health: seen.Health, dot: true, y: middle, height: min(height, 32), by: []*Evaluator{itsRow}})
	if open {
		height = line.height
	}
	l.y += height
}

func (l *listLayout) whatAStreamSays(t *Thing, file, itself *Evaluator, y, apart float64) {
	press := l.opened.toStatusOf(t)
	there := mark{FollowedMark: runstatus.FollowedMark{Row: t.Key, Press: &press, Hint: runstatus.Hint{Says: []string{workedOutThere}, Does: seeHowThere}}, evaluators: []*Evaluator{file}, inFull: engine.EndStatus}
	own := mark{FollowedMark: runstatus.FollowedMark{Row: t.Key}, evaluators: []*Evaluator{itself}}
	if !l.names {
		if file != nil {
			there.Kind, there.Dashed, there.X, there.Y, there.Width, there.Height = evaluator, true, l.itself-3, y-8, 13, 7
			l.put(there)
		}
		l.mini(own, l.itself+12, y+8, 1)
		return
	}
	if file != nil {
		l.pill(there, l.itself-12, y-apart, file.Part, sized{height: 18, size: smallTextSize, inFull: engine.EndStatus})
	}
	l.pill(own, l.itself, y+apart, itself.Part, sized{height: 18, size: smallTextSize})
}

func (l *listLayout) statusesElsewhere(key, row string, of []*Thing, x, y, wide, high float64, per int) {
	var statuses []*Evaluator
	for _, t := range of {
		statuses = append(statuses, t.its(engine.TheStatus))
	}
	press := l.to(engine.EndStatus)
	m := mark{FollowedMark: runstatus.FollowedMark{Key: key, Row: row, Dashed: true, Press: &press,
		Hint: runstatus.Hint{Label: fmt.Sprintf("The status of %d more", len(of)), Says: []string{workedOutThere}, Does: "Click to go there"}}, evaluators: statuses, inFull: engine.EndStatus, many: true}
	if !l.names {
		m.Kind, m.Health = status, worst(of)
		l.disc(m, l.statuses, y, 5.2)
		return
	}
	step := (wide - 6) / float64(per)
	m.Kind, m.X, m.Y, m.Width, m.Height, m.Radius, m.Colour = box, x, y, wide, high, rounded(5), "paper"
	l.put(m)
	lines := (len(of) + per - 1) / per
	down := min(7, (high-4)/float64(lines))
	for i, e := range statuses {
		l.disc(mark{FollowedMark: runstatus.FollowedMark{Kind: status, Of: key, Row: row, Health: e.Health}, evaluators: []*Evaluator{e}, inside: true},
			x+(float64(i%per)-float64(per-1)/2)*step, y+(float64(i/per)-float64(lines-1)/2)*down, min(2.4, step*.4, down*.42))
	}
}

func (l *listLayout) theRest(rest []*Thing, press runstatus.FollowedAsked) {
	y, key, name := l.y+l.high/2, "rows folded", fmt.Sprintf("%d more", len(rest))
	l.label(row{key: key, name: name, width: l.toRow, press: &press, says: []string{words.Capitalize(theRestSays(rest))}})
	var rows []*Evaluator
	for _, t := range rest {
		rows = append(rows, t.its(engine.ItsRow))
	}
	l.statusesElsewhere("statuses of "+key, key, rest, l.statuses+24, y, 66, l.high-4, (len(rest)+1)/2)
	if l.names {
		l.stateIn(key, name, y, l.stateHeard(rows...), "State of all of them", &press)
	}
	l.put(mark{FollowedMark: runstatus.FollowedMark{Key: "evaluators of " + key, Kind: evaluator, Row: key, X: l.toRow, Y: y, Width: 16 * l.scale, Height: 9, Press: &press,
		Hint: runstatus.Hint{Label: fmt.Sprintf("%d rows", len(rest)), Says: []string{"One evaluator for each"}, Does: "Click to see them"}}, evaluators: rows, many: true})
	health := worst(rest)
	if health == "" || health == runstatus.HealthNone {
		health = runstatus.HealthOK
	}
	l.items = append(l.items, listItem{key: key, name: name, says: words.Capitalize(theRestSays(rest)), health: health, dot: true, y: y, height: l.high, by: rows})
	l.y += l.high
}

func (l *listLayout) rowsOfAutomations() {
	var rows []*Evaluator
	for _, t := range l.Things {
		if e := t.its(engine.ItsRow); isAutomation(t) && e != nil {
			rows = append(rows, e)
		}
	}
	if len(rows) == 0 {
		return
	}
	says := "rows"
	if l.names {
		says = fmt.Sprintf("the %d rows", len(rows))
	}
	press := l.to(engine.EndAutomations)
	l.label(row{key: "their rows", name: edge.Nouns, icon: edge.IconClock})
	l.pill(mark{FollowedMark: runstatus.FollowedMark{Key: "rows of all " + edge.Nouns, Row: "their rows", Press: &press,
		Hint: runstatus.Hint{Label: words.Counted(len(rows), "row"), Says: []string{l.hearsWhy + ". Worked out in Automations"}, Does: "Click to go there"}}, evaluators: rows, many: true},
		l.rowsPill, l.y+l.high/2, says, sized{height: 18, size: smallTextSize, inFull: engine.EndAutomations})
	l.y += l.high
}

func (l *listLayout) ofARemote(rows []Row) {
	t := l.things["remote:"+rows[0].Remote]
	pieces := slices.DeleteFunc(ofState(l.end(l.word).Shows), func(p string) bool { return thingOf(p) != t.Key })
	l.label(row{key: t.Key, name: t.Name, icon: t.Icon})
	l.stateIn(t.Key, t.Name, l.y+l.high/2, pieces, "What was last heard of it, with its own rows", nil)
	for i, r := range rows {
		name := r.Name
		if i == 0 || len(rows) <= mostOfARemote {
			name = strings.TrimPrefix(name, t.Name+":")
		}
		key := t.Key
		if i > 0 {
			key += fmt.Sprint(" ", i)
		}
		if r.Name != t.Name+"'s" && !strings.HasPrefix(r.Name, t.Name+": ") {
			name = t.Name + ": " + name
		}
		l.items = append(l.items, listItem{key: key, name: name, says: r.Says, health: r.Health, dot: true, y: l.y + l.high/2, height: l.high, pieces: pieces})
		l.y += l.high
	}
}

func (l *listLayout) fromTheApp() {
	y := l.y + l.high/2
	l.label(row{key: "the clock", name: "The clock", icon: edge.IconClock})
	l.disc(mark{FollowedMark: runstatus.FollowedMark{Key: l.Tick, Kind: state, Row: "the clock"}, pieces: []string{l.Tick}}, l.state, y, 3)
	l.pill(mark{FollowedMark: runstatus.FollowedMark{Row: "the clock"}, evaluators: []*Evaluator{l.day}}, l.dayPill, y, l.dayWord, sized{height: 18, size: smallTextSize})
	l.y += l.high
	l.label(row{key: "what exists", name: "The app", icon: edge.IconGear})
	pieces, exists := l.notYetHeld(ofState(l.end(l.word).Shows)), []string{}
	for _, p := range pieces {
		exists = append(exists, l.inWords(input{name: p}).name)
	}
	l.stateIn("what exists", "What exists", l.y+l.high/2, pieces, strings.Join(exists, ". "), nil)
	l.y += l.high
	for _, e := range l.others {
		l.label(row{key: e.Name, name: l.inWords(input{e.Name, e}).name})
		l.mini(mark{FollowedMark: runstatus.FollowedMark{Row: e.Name}, evaluators: []*Evaluator{e}}, l.itself, l.y+l.high/2, l.scale)
		l.y += l.high
	}
}

func (l *listLayout) needed(r row) {
	if l.names {
		l.label(r)
		return
	}
	if r.icon != "" {
		l.icon(r.icon, l.toRow+6, l.y+l.high/2, 14, r.key)
	}
	l.write(runstatus.FollowedText{Text: r.name, X: l.toRow + 16, Y: l.y + l.high/2, Tone: second, Of: r.key})
}

func (l *listLayout) whatTheyNeed(own, rest []*Thing) {
	l.write(runstatus.FollowedText{Text: "What they need", X: l.needsHead, Y: l.y + l.high/2 + 2, Bold: true})
	l.y += l.high
	count := len(own)
	if len(rest) > 0 {
		count++
	}
	lane := func(i int) float64 {
		return l.toRow - 16 - float64(i+1)*l.lanes
	}
	for i, t := range own {
		y, itself := l.y+l.high/2, t.its(engine.WhatItSays)
		l.needed(row{key: t.Key, name: t.Name, icon: t.Icon})
		if s := t.its(engine.TheStatus); s != nil && slices.Contains(itself.Hears, s) {
			l.statusElsewhere(t, l.statuses, y, l.neededRadius)
		}
		pieces := l.stateHeard(itself)
		if l.names {
			l.stateIn(t.Key, t.Name, y, pieces, words.Counted(len(pieces), "piece")+" of state", nil)
		}
		x := l.itself
		if t.Kind == "sign-in" {
			x = l.signIn
		}
		l.mini(mark{FollowedMark: runstatus.FollowedMark{Row: t.Key}, evaluators: []*Evaluator{itself}, lane: lane(count - 1 - i)}, x, y, l.neededScale)
		l.y += l.high
	}
	if len(rest) > 0 {
		l.theOthersNeeded(rest, lane(0))
	}
}

func (l *listLayout) theOthersNeeded(rest []*Thing, lane float64) {
	y, key, name := l.y+l.high/2, "needs folded", fmt.Sprintf("%d more", len(rest))
	press := l.opened.turned(allOf + needs)
	l.needed(row{key: key, name: name, width: l.toRow - 16, press: &press, says: []string{words.Capitalize(theRestSays(rest))}})
	var itself []*Evaluator
	var heard []*Thing
	for _, t := range rest {
		e := t.its(engine.WhatItSays)
		if itself = append(itself, e); slices.Contains(e.Hears, t.its(engine.TheStatus)) {
			heard = append(heard, t)
		}
	}
	if len(heard) > 0 {
		l.statusesElsewhere("statuses of "+key, key, heard, l.statuses+12, y, 46, min(18, l.high-4), max(3, (len(heard)+1)/2))
	}
	if l.names {
		l.stateIn(key, name, y, l.stateHeard(itself...), "State of all of them", &press)
	}
	l.put(mark{FollowedMark: runstatus.FollowedMark{Key: "evaluators of " + key, Kind: evaluator, Row: key, X: l.itself, Y: y, Width: 16, Height: 9, Press: &press,
		Hint: runstatus.Hint{Label: "What they say of themselves", Says: []string{"One evaluator for each"}, Does: "Click to see them"}}, evaluators: itself, many: true, fold: needs, lane: lane})
	l.y += l.high
}

func (l *listLayout) whetherItStarted() {
	y := l.y + l.high/2
	if !l.names {
		l.write(runstatus.FollowedText{Text: "whether it started", X: l.state + 10, Y: y, Size: 11.5, Tone: second, Of: "its start"})
	}
	l.disc(mark{FollowedMark: runstatus.FollowedMark{Key: "its start", Kind: state, Row: "its start", Hint: runstatus.Hint{Label: "Whether it started, and all was heard once", Says: []string{"Until then, every row is grey"}}}, pieces: l.starting}, l.state, y, 3)
	l.label(row{key: "its start", name: "Its start", icon: edge.IconHome})
	l.y += l.high
}

func (l *listLayout) wayInAList(from, to *mark, _, _ *Evaluator) route {
	out, in := from.right(), to.left()
	under, isARow := at{X: in.X, Y: in.Y + 3}, l.isARow(to)
	switch {
	case to == l.bars:
		return route{points: routes.Plain(out, at{X: in.X, Y: out.Y}), faint: from.Kind == state}
	case from.Key == "its start":
		return route{points: along(4, out, l.toRow-12, under), faint: true, unseen: true}
	case from.lane > 0 && isARow && from.fold == "":
		l.joint(from.lane, under.Y)
		return route{points: along(4, out, from.lane, under)}
	case from.lane > 0 && isARow, from.Kind == box && to.Row != from.Row, from.fold != "" || to.fold != "" && from.Row != to.Row:
		return route{points: routes.Curve(out, in), unseen: true}
	}
	return route{points: straight(out, in), faint: from.Kind == state}
}

func (l *listLayout) isARow(m *mark) bool {
	return len(m.evaluators) > 0 && m.evaluators[0].Part == engine.ItsRow
}

const inTheList = " in the list"

func (l *listLayout) theList(to float64) {
	x, right, pad := l.listX, l.listX+l.listWide, l.listPad
	l.card(l.word, x+l.listWide/2, to/2+1, l.listWide, to-2, l.title, "The list as you see it in the app", nil)
	radius, nameSize := 4.6, textSize
	if l.high < 26 {
		radius = 3.6
	}
	for _, item := range l.items {
		key := item.key + inTheList
		is := l.put(mark{FollowedMark: runstatus.FollowedMark{Key: key, Kind: reached, Row: item.key, X: x + l.listWide/2, Y: item.y, Width: l.listWide - 8, Height: item.height - 1, Radius: rounded(5)}})
		points := routes.Plain(at{X: l.bars.X + l.bars.Width/2, Y: item.y}, at{X: x, Y: item.y})
		l.lines = append(l.lines, &line{FollowedLine: runstatus.FollowedLine{From: l.bars.Key, To: is.Key, Points: points}, forOnly: item.by, forPieces: item.pieces})
		l.disc(mark{FollowedMark: runstatus.FollowedMark{Key: "health of " + key, Of: key, Kind: status, Health: item.health}, with: is}, x+pad+4, item.y, radius)
		name, says := lettering.Cut(item.name, nameSize, l.listWide*.56), item.says
		if !l.names {
			says = words.Capitalize(strings.TrimPrefix(says, "Next: "))
		}
		l.write(runstatus.FollowedText{Text: name, X: x + pad + 15, Y: item.y, Size: nameSize, Of: key})
		room := l.listWide - lettering.Width(name, nameSize) - 15 - pad*2 - 6
		l.write(runstatus.FollowedText{Key: "says of " + key, Text: lettering.Cut(says, nameSize-.5, room), X: right - pad, Y: item.y, Size: nameSize - .5, Align: "right", Tone: second, Of: key})
	}
}

func (l *listLayout) listHeadings() {
	middle, toStatus := l.listX+l.listWide/2, l.to(engine.EndStatus)
	if !l.names {
		l.heading("Status ↗", "", l.statuses+10, &toStatus)
		l.heading("What you see", "", middle, nil)
		return
	}
	l.heading("State", "what the app knows", l.state-66, nil)
	l.heading("Status ↗", "from its graph", l.statuses, &toStatus)
	if !l.streams {
		l.heading("Its row", "", l.toRow, nil)
		l.heading("What you see", "each line ends in its row", middle, nil)
		return
	}
	l.heading("What it says", "of itself", l.itself, nil)
	l.heading("What you see", "", middle, nil)
}
