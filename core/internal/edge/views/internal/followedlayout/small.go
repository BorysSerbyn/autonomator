package followedlayout

import (
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	hearsAThing = 36.0
	dotStep     = 11.0
	mostRemotes = 2
)

type heard struct {
	name, says   string
	height, left float64
	draw         func(x, y float64)
}

func (l *layout) aPiece(piece, name, says string) heard {
	return heard{name: name, height: hearsAThing, draw: func(x, y float64) {
		l.disc(mark{FollowedMark: runstatus.FollowedMark{Key: piece, Kind: state, Hint: runstatus.Hint{Label: name, Says: []string{says}}}, pieces: []string{piece}}, x, y, 4)
	}}
}

func (l *layout) theDay() heard {
	return heard{name: "The clock", height: 38, left: 132, draw: func(x, y float64) {
		l.disc(mark{FollowedMark: runstatus.FollowedMark{Key: l.Tick, Kind: state}, pieces: []string{l.Tick}}, x-132, y, 4)
		l.pill(mark{evaluators: []*Evaluator{l.day}}, x-50, y, l.day.Part, sized{size: textSize})
	}}
}

func (l *layout) theAppsStatus(name, says string, radius, shift, height float64, hint runstatus.Hint) heard {
	press := l.opened.to(engine.EndStatus)
	whole := l.core.its(engine.WithTheRemotes)
	return heard{name: name, says: says, height: height, left: radius*2 + shift/2, draw: func(x, y float64) {
		hint.Does = "Click for its graph"
		l.circle(mark{FollowedMark: runstatus.FollowedMark{Dashed: true, Health: whole.Health, Press: &press, Hint: hint}, evaluators: []*Evaluator{whole}, inFull: engine.EndStatus}, x-shift, y, radius)
	}}
}

type dots struct {
	name, says string
	key        string
	hint       runstatus.Hint
	each       []mark
	holds      mark
}

func (l *layout) aDotForEach(d dots) heard {
	per := 6
	if l.tall {
		per = 7
	}
	lines, left := (len(d.each)+per-1)/per, 78.0
	if l.tall {
		left = 90
	}
	return heard{name: d.name, says: d.says, height: max(46, float64(lines)*dotStep+26), left: left, draw: func(x, y float64) {
		wide, high := float64(min(per, len(d.each)))*dotStep+8, float64(lines)*dotStep+8
		m := d.holds
		m.Key, m.Kind, m.Width, m.Height, m.Radius, m.Colour, m.Hint, m.many = d.key, box, wide, high, rounded(6), "paper", d.hint, true
		m.X, m.Y = x-wide/2+6, y
		l.put(m)
		for i, dot := range d.each {
			dot.Of, dot.inside = d.key, true
			dot.X = m.X - wide/2 + 4 + (float64(i%per)+.5)*dotStep
			dot.Y = m.Y - high/2 + 4 + (float64(i/per)+.5)*dotStep
			l.put(dot)
		}
	}}
}

func (l *layout) listensTo(word string) []heard {
	var automations, remotes []*Thing
	for _, t := range l.Things {
		if isAutomation(t) {
			automations = append(automations, t)
		}
		if t.Kind == "remote" {
			remotes = append(remotes, t)
		}
	}
	whichRemotes := l.aPiece(l.core.Key+": lines", "Which remotes there are", "A line from the app to each")
	switch word {
	case engine.EndNotifications:
		all := []heard{
			l.theAppsStatus("Status ↗", "when something turns red", 17, 0, 66, runstatus.Hint{Label: "Status", Says: []string{"Sends one when something turns red, and when it's well again"}}),
			l.aPiece("tool:notify_me: the notices", "What was sent", "The notifications kept in memory"),
		}
		if len(automations) > 0 {
			all = append(all, l.aDotForEach(l.notAcknowledged(automations)))
		}
		return append(append(all, l.heardOf(remotes)...), whichRemotes)
	case engine.EndRemotes:
		var all []heard
		for _, t := range remotes {
			all = append(all, heard{name: t.Name + "'s status ↗", height: 42, draw: func(x, y float64) { l.statusElsewhere(t, x, y, 7) }})
			if len(remotes) <= mostRemotes {
				all = append(all, l.aPiece(t.Key+": definition", "What's in its file", "How it's reached"), l.aPiece(t.Key+": state", "What was last heard of it", "With what's on it"))
			}
		}
		if len(remotes) > mostRemotes {
			all = append(all, l.heardOf(remotes)...)
		}
		return append(all, whichRemotes, l.theDay())
	case engine.EndSetup:
		return []heard{l.theAppsStatus("The app's status ↗", "with the remotes", 25, 16, 90, runstatus.Hint{Label: engine.WithTheRemotes, Says: []string{"Setup is worked out from it alone"}})}
	case engine.EndUpdates:
		all := []heard{
			l.aPiece("installed app: release", "The latest release", "As it was last asked for"),
			l.aPiece("installed app: blocked", "Whether it can update", "Whether this install can update itself"),
			l.aPiece("installed app: attempt", "The last try to update", "How it went"),
			l.aPiece("config: content", "The settings", "Whether it may update on its own"),
		}
		if len(automations) > 0 {
			all = append(all, l.aDotForEach(l.howTheirRunsGo(automations)))
		}
		return append(all, l.aPiece(l.core.Key+": what exists", "What exists", "Which "+edge.Nouns+" there are"), l.aPiece(l.Tick, "The clock", "Its last tick"))
	}
	return []heard{l.aPiece("backend: usage", "What was last read", "The plan's limits, or what was spent"), l.theDay()}
}

func (l *layout) notAcknowledged(automations []*Thing) dots {
	d := dots{name: "Not acknowledged", says: "by me, of each " + edge.Noun, key: "not acknowledged", hint: runstatus.Hint{Label: "What I haven't acknowledged", Says: []string{"A dot for each " + edge.Noun + ", yellow when one of its notifications waits"}}}
	for _, t := range automations {
		piece := t.Key + ": waiting"
		d.holds.pieces = append(d.holds.pieces, piece)
		dot := mark{FollowedMark: runstatus.FollowedMark{Key: piece, Kind: state, Width: 5.2, Height: 5.2}, pieces: []string{piece}}
		if l.Waiting[t.Name] {
			dot.Kind, dot.Health = status, runstatus.HealthAttention
		}
		d.each = append(d.each, dot)
	}
	return d
}

func (l *layout) howTheirRunsGo(automations []*Thing) dots {
	press := l.opened.to(engine.EndStatus)
	d := dots{name: "How their runs go ↗", says: "it waits for all of them", key: "how all runs go", hint: runstatus.Hint{Label: "How each " + edge.Noun + "'s runs go", Says: []string{workedOutThere + ". An update waits until none is running"}, Does: "Click to go there"}}
	d.holds.Dashed, d.holds.Press, d.holds.inFull = true, &press, engine.EndStatus
	for _, t := range automations {
		if e := t.its(engine.HowItsRunsGo); e != nil {
			d.holds.evaluators = append(d.holds.evaluators, e)
			d.each = append(d.each, mark{FollowedMark: runstatus.FollowedMark{Key: e.Name, Kind: evaluator, Width: 8, Height: 4.4}, evaluators: []*Evaluator{e}})
		}
	}
	return d
}

func (l *layout) heardOf(remotes []*Thing) []heard {
	if len(remotes) > mostRemotes {
		var pieces []string
		for _, t := range remotes {
			pieces = append(pieces, t.Key+": definition", t.Key+": state")
		}
		return []heard{{name: "What was heard of them", height: hearsAThing, draw: func(x, y float64) {
			l.port(mark{FollowedMark: runstatus.FollowedMark{Key: "heard of the remotes", Hint: runstatus.Hint{Label: fmt.Sprintf("What was last heard of %d remotes", len(remotes))}}}, x, y, 16, pieces)
		}}}
	}
	var all []heard
	for _, t := range remotes {
		all = append(all, l.aPiece(t.Key+": state", "What was heard of "+t.Name, "With the notifications it has"))
	}
	return all
}

type smallColumns struct{ mark, only, end, wide float64 }

func (l *layout) small(g graph) {
	w := min(l.width, 1000)
	more, less := max(0, w-741), max(0, 741-w)
	x := smallColumns{mark: 244 + more*.15, only: 368 + more*.38, wide: 278 + more*.2 - less}
	if x.end = w - 10 - x.wide/2; l.tall {
		w = min(l.width, 380)
		x = smallColumns{mark: w - 50, only: w/2 + 10, end: w / 2, wide: w - 24}
	}
	shows, all, high, total := l.shows(g.word), l.listensTo(g.word), l.endHeight(g.word), 0.0
	for _, h := range all {
		total += h.height
	}
	y := 6.0
	if !l.tall {
		y = max(0, (high-total)/2) + max(0, (l.height-max(total, high))*.36)
	}
	from := y
	for _, h := range all {
		middle, textX := y+h.height/2, x.mark-h.left-14
		h.draw(x.mark, middle)
		if h.says != "" {
			l.write(runstatus.FollowedText{Text: h.says, X: textX, Y: middle + 9, Size: 11.5, Align: "right", Tone: second})
			middle -= 8
		}
		l.write(runstatus.FollowedText{Text: h.name, X: textX, Y: middle, Size: 13, Align: "right"})
		y += h.height
	}
	middle, endY, says := (from+y)/2, (from+y)/2, shows.Part
	if l.tall {
		middle = y + 28
		endY = middle + 40 + high/2
	}
	if g.word == engine.EndNotifications {
		says = "notifications"
	}
	only := l.pill(mark{evaluators: []*Evaluator{shows}}, x.only, middle, says, sized{size: 13, height: 28})
	end := l.card(g.word, x.end, endY, x.wide, high, g.title, "As you see it in the app", l.opensPage(g.word))
	l.whatYouSee(g.word, end)
	l.wire(func(from, to *mark, _, _ *Evaluator) route {
		if l.tall && to == only {
			return route{points: bent(9, from.right(), at{X: w - 18, Y: from.Y}, at{X: w - 18, Y: middle}, to.right())}
		}
		return route{points: straight(from.right(), to.left())}
	})
	l.link(only, end, shows, func() route {
		if l.tall {
			return route{points: plain(at{X: only.X, Y: only.Y + 14}, at{X: only.X, Y: end.Y - high/2})}
		}
		return route{points: straight(only.right(), end.left())}
	})
	if g.word == engine.EndNotifications {
		from, to := l.named[theCircle], l.named["tool:notify_me: the notices"]
		l.causes(from, to, plain(at{X: to.X, Y: from.Y + 22}, at{X: to.X, Y: to.Y - 7}))
	}
	if !l.tall {
		l.heading("What it listens to", "", x.mark-60, nil)
		l.heading("One evaluator", "its own", x.only, nil)
		l.heading("What you see", "", x.end, nil)
	}
	l.drawnWide, l.drawnTo = w, max(y, endY+high/2)+8
}
