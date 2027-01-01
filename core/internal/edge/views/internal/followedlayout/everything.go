package followedlayout

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/lettering"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/routes"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type allOfAKind struct {
	word, title, icon string
	down              float64
}

const (
	itsOwn   = "own"
	theClock = "clock"

	widest = 1120.0

	theLastRow = 8.0
)

var everyKind = []allOfAKind{
	{string(Automations), "Automations", edge.IconClock, 1},
	{needs, "What they need", edge.IconPlug, 3},
	{string(Remotes), "Remotes", edge.IconServer, 5},
	{itsOwn, "The app itself", edge.IconGear, 7},
	{theClock, "The clock", edge.IconClock, theLastRow},
}

func kindIn(t *Thing) string {
	switch {
	case isAutomation(t), isBesideOne(t):
		return string(Automations)
	case t.Key == theApp, t.Group == Internal, t.Group == Shared:
		return itsOwn
	case t.Kind == "remote":
		return string(Remotes)
	}
	return needs
}

func (d *drawn) pieceKind(piece string) string {
	if piece == d.Tick {
		return theClock
	}
	if t := d.things[thingOf(piece)]; t != nil {
		return kindIn(t)
	}
	return itsOwn
}

var lastOnes = []string{engine.ShowsTheWatch, engine.WithTheRemotes, engine.TheStatus, engine.TheVerdict, engine.HowItsHooksGo}

func (d *drawn) lastSteps() (each []*Evaluator) {
	for _, part := range lastOnes {
		if e := d.core.its(part); e != nil {
			each = append(each, e)
		}
	}
	return each
}

func (l *layout) everything() {
	w, phone := min(l.width, widest), l.width < 480
	gap, top := max(58, min(84, (l.height-10)/(theLastRow+1))), 0.0
	if l.tall {
		gap = max(56, min(74, (l.height-10)/(theLastRow+1)))
	}
	if top = gap/2 + 2; l.tall {
		top = 34
	}
	more := max(0, w-741)
	nameX, portX, pillX, autosX, endWidth := 16.0, 146+more*.1, 226+more*.2, 330+more*.3, 186+min(40, more*.15)
	endX := w - 44 - endWidth/2
	if l.tall {
		nameX, portX, pillX, autosX, endWidth = 10, 14, 100, 190, 176
		if phone {
			pillX, autosX, endWidth = 74, 134, 142
		}
		endX = w - 8 - endWidth/2
	}
	lasts := l.lastSteps()
	apart := func(e *Evaluator) bool {
		return e == l.day || slices.Contains(lasts, e) || slices.ContainsFunc(l.Ends, func(end End) bool { return end.Shows == e })
	}
	for _, kind := range everyKind {
		y := top + kind.down*gap
		var evaluators []*Evaluator
		var things []*Thing
		for _, e := range l.Each {
			if kindIn(e.Of) == kind.word && !apart(e) {
				if evaluators = append(evaluators, e); !isBesideOne(e.Of) && !slices.Contains(things, e.Of) {
					things = append(things, e.Of)
				}
			}
		}
		var pieces []string
		for _, p := range l.pieces {
			if l.pieceKind(p) == kind.word {
				pieces = append(pieces, p)
			}
		}
		l.kindNamed(kind, len(things), nameX, y)
		says, height := fmt.Sprintf("%s of state", words.Counted(len(pieces), "piece")), min(46, 12+float64(len(pieces))/14)
		if l.tall {
			height = min(24, height)
		}
		if kind.word == theClock {
			says, height = "When it last ticked, every 30 seconds", 14
		}
		if kind.word == needs && len(things) > 0 {
			says += ", of " + ofWhichKinds(things)
		}
		if len(pieces) > 0 {
			l.port(mark{FollowedMark: runstatus.FollowedMark{Key: "state of all " + kind.word, Hint: runstatus.Hint{Label: kind.title, Says: []string{says}}}}, portX, y, height, pieces)
		}
		if len(evaluators) == 0 {
			continue
		}
		x, says, high := pillX, words.Counted(len(evaluators), "evaluator"), min(46, 22+float64(len(evaluators))/17)
		if kind.word == string(Automations) {
			x = autosX
		}
		if l.tall {
			says, high = fmt.Sprint(len(evaluators)), min(24, high)
		}
		hint := runstatus.Hint{Label: kind.title, Does: "Click to see each, in Status"}
		if kind.word == needs {
			hint.Says = []string{words.Capitalize(ofWhichKinds(things))}
		}
		to := l.to(engine.EndStatus)
		l.pill(mark{FollowedMark: runstatus.FollowedMark{Key: allOf + kind.word, Press: &to, Hint: hint}, evaluators: evaluators, many: true}, x, y, says, sized{size: textSize, height: high})
	}
	if l.day != nil {
		says := l.day.Part
		if l.tall {
			says = "the day"
		}
		l.pill(mark{evaluators: []*Evaluator{l.day}}, autosX, top+theLastRow*gap, says, sized{size: textSize, height: 22})
	}
	for i, g := range graphs[1:] {
		if end := l.end(g.word); end.Shows != nil {
			l.endInShort(g, end, lasts, endX, top+float64(i)*gap, endWidth, min(gap-10, 50))
		}
	}
	l.wire(func(from, to *mark, _, _ *Evaluator) route { return l.wayInAll(from, to, portX) })
	for _, is := range l.lines {
		is.Width = .8 + min(3, math.Sqrt(float64(is.count))*.38)
	}
	if status, notices := l.named[endOf(engine.EndStatus)], l.named[endOf(engine.EndNotifications)]; !l.tall && status != nil && notices != nil {
		x := endX + endWidth/2
		l.causes(status, notices, routes.Bent(9, at{X: x, Y: status.Y}, at{X: x + 14, Y: status.Y}, at{X: x + 14, Y: notices.Y}, at{X: x + 4, Y: notices.Y}))
		l.write(runstatus.FollowedText{Text: "sends one when something turns red", X: x + 28, Y: (status.Y + notices.Y) / 2, Size: 11.5, Align: "center", Tone: second, Upright: true})
	}
	stateX, evaluatorsX := portX-34, autosX-14
	if l.tall {
		stateX, evaluatorsX = 28, (pillX+autosX)/2+6
	}
	l.heading("State", "what the app knows", stateX, nil)
	l.heading("Evaluators", "each works out one thing", evaluatorsX, nil)
	l.heading("What you see", "click one for its graph", endX, nil)
	l.drawnWide, l.drawnTo = w, top+theLastRow*gap+34
}

func (l *layout) kindNamed(kind allOfAKind, things int, x, y float64) {
	sub := words.Counted(things, "thing")
	if kind.word == string(Automations) {
		sub = fmt.Sprintf("%d of them", things)
	}
	if kind.word == theClock {
		sub = ""
	}
	of := "state of all " + kind.word
	if l.tall {
		l.icon(kind.icon, x+6, y-22, 14, of)
		l.write(runstatus.FollowedText{Text: kind.title, X: x + 18, Y: y - 22, Size: 13, Bold: true, Of: of})
		if sub != "" {
			l.write(runstatus.FollowedText{Text: fmt.Sprint(things), X: x + 24 + lettering.Width(kind.title, 13)*lettering.Bold, Y: y - 22, Size: 11.5, Tone: second, Of: of})
		}
		return
	}
	if sub != "" {
		l.write(runstatus.FollowedText{Text: sub, X: x + 22, Y: y + 9, Size: 11.5, Tone: second, Of: of})
		y -= 8
	}
	l.icon(kind.icon, x+6, y, 14, of)
	l.write(runstatus.FollowedText{Text: kind.title, X: x + 22, Y: y, Size: 13, Bold: true, Of: of})
}

func ofWhichKinds(things []*Thing) string {
	var said []string
	for _, kind := range kinds {
		n, called := 0, ""
		for _, t := range things {
			if t.Kind == kind {
				n, called = n+1, strings.ToLower(t.Called)
			}
		}
		if n > 0 {
			said = append(said, words.Counted(n, called))
		}
	}
	return strings.Join(said, ", ")
}

func endOf(word string) string { return "end of " + word }

func (l *layout) endInShort(g graph, end *End, lasts []*Evaluator, x, y, width, height float64) {
	evaluators, says := []*Evaluator{end.Shows}, "The last step, and what you see in the app"
	if g.word == engine.EndStatus {
		says = "The last five steps, and the app's colour"
		evaluators = append(evaluators, slices.DeleteFunc(slices.Clone(lasts), func(e *Evaluator) bool { return e == end.Shows })...)
	}
	to := l.to(g.word)
	key, left := endOf(g.word), x-width/2
	l.put(mark{FollowedMark: runstatus.FollowedMark{Key: key, Kind: endOfAll, X: x, Y: y, Width: width, Height: height, Radius: rounded(10), Press: &to,
		Hint: runstatus.Hint{Label: g.title, Says: []string{says}, Does: "Click to go to " + g.title}}, evaluators: evaluators})
	l.ends[g.word] = key
	narrow, textX := width < 150, left+52
	switch {
	case g.word == engine.EndStatus:
		radius := 16.0
		if narrow {
			radius = 13
		}
		l.circle(mark{FollowedMark: runstatus.FollowedMark{Of: key, Health: end.Shows.Health}}, left+26, y, radius)
	case narrow:
		textX = left + 29
		l.icon(g.icon, left+15, y, 15, key)
	default:
		l.icon(g.icon, left+26, y, 18, key)
	}
	l.write(runstatus.FollowedText{Text: g.title, X: textX, Y: y - 8, Size: 13, Bold: true, Of: key})
	l.write(runstatus.FollowedText{Key: "short " + key, Text: lettering.Cut(l.says(g.word), 11.5, left+width-textX-7), X: textX, Y: y + 9, Size: 11.5, Tone: second, Of: key})
}

func rounded(radius float64) *float64 { return &radius }

const theCircle = "the app's circle"

func (l *layout) circle(m mark, x, y, radius float64) *mark {
	m.Key, m.Kind = theCircle, app
	is := l.disc(m, x, y, radius)
	l.icons = append(l.icons, runstatus.FollowedIcon{Name: edge.IconHome, X: x, Y: y, Size: radius * 1.05, Of: theCircle, Stays: m.Stays})
	return is
}

func (l *layout) causes(from, to *mark, points []runstatus.FollowedPoint) {
	l.lines = append(l.lines, &line{FollowedLine: runstatus.FollowedLine{From: from.Key, To: to.Key, Points: points, Width: 1.2, Dashed: true}})
}

func (l *layout) wayInAll(from, to *mark, portX float64) route {
	if from.Kind == endOfAll {
		return route{points: routes.Plain(at{X: from.X, Y: from.Y + from.Height/2}, at{X: to.X, Y: to.Y - to.Height/2})}
	}
	kind, isPort := strings.CutPrefix(from.Key, "state of all ")
	block := l.named[allOf+kind]
	if !isPort || kind == theClock || block == nil || block == to {
		return route{points: straight(from.right(), to.left()), faint: kind == theClock}
	}
	low, past := from.Y+block.Height/2+6, block.X+block.Width/2+4
	if to.X < past+20 {
		return route{points: routes.Curve(from.right(), to.left()), faint: true}
	}
	under := at{X: portX + 26, Y: low}
	points := routes.Curve(from.right(), under)
	points = append(points, routes.Plain(at{X: past, Y: low})...)
	return route{points: append(points, routes.Curve(at{X: past, Y: low}, to.left())[1]), faint: true}
}

func (l *layout) says(word string) string {
	seen := l.Seen
	switch word {
	case engine.EndStatus:
		return l.Status
	case engine.EndAutomations:
		bad := 0
		for _, r := range seen.Automations {
			if r.Remote == "" && isBad(r.Health) {
				bad++
			}
		}
		own := own(seen.Automations)
		if bad > 0 {
			return fmt.Sprintf("%d of %s", bad, needMeOf(bad, own))
		}
		return words.Counted(own, "automation")
	case engine.EndStreams:
		return words.Counted(own(seen.Streams), "stream")
	case engine.EndProviders:
		return words.Counted(len(seen.Providers), "provider")
	case engine.EndNotifications:
		return l.notificationsSay()
	case engine.EndRemotes:
		switch n := len(seen.Remotes); n {
		case 0:
			return "None"
		case 1:
			return seen.Remotes[0].Name + ": " + words.Uncapitalize(seen.Remotes[0].Says)
		default:
			return words.Counted(n, "remote")
		}
	case engine.EndSetup:
		if n := len(seen.Setup); n > 0 {
			return words.Counted(n, "thing") + " left"
		}
		return "Nothing left"
	case engine.EndUpdates:
		return seen.Update.Short
	}
	return "how they hang together"
}

func needMeOf(bad, of int) string {
	if bad == 1 {
		return fmt.Sprintf("%d needs me", of)
	}
	return fmt.Sprintf("%d need me", of)
}

func own(rows []Row) (n int) {
	for _, r := range rows {
		if r.Remote == "" {
			n++
		}
	}
	return n
}

func (l *layout) notificationsSay() string {
	waits := 0
	for _, n := range l.Seen.Notices {
		if n.Waits {
			waits++
		}
	}
	switch {
	case waits == 1:
		return "1 waits for me"
	case waits > 1:
		return fmt.Sprintf("%d wait for me", waits)
	}
	return "None waits for me"
}
