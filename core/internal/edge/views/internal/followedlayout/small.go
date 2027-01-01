package followedlayout

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/routes"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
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

type input struct {
	name string
	by   *Evaluator
}

func (in input) kind() string {
	kind, _, _ := strings.Cut(thingOf(in.name), ":")
	return kind
}

func (in input) isLike() string {
	_, part := parted(in.name)
	return in.kind() + ": " + part
}

type inWords struct {
	like, name, says string
	hint             runstatus.Hint
}

func aPiece(like, name, says string) inWords {
	return inWords{like, name, "", runstatus.Hint{Label: name, Says: []string{says}}}
}

const (
	aRemote     = "remote"
	aProvider   = "provider"
	theyWait    = "automation: waiting"
	noticesKept = "tool:notify_me: the notices"
)

var inputsInOrder = []inWords{
	{like: theApp + ": " + engine.WithTheRemotes},
	aPiece("tool: the notices", "What was sent", "The notifications kept in memory"),
	{theyWait, "Not acknowledged", "by me, of each " + edge.Noun, runstatus.Hint{Label: "What I haven't acknowledged", Says: []string{"A dot for each " + edge.Noun + ", yellow when one of its notifications waits"}}},
	{like: aRemote + ": " + engine.TheStatus},
	aPiece(aRemote+": definition", "What's in its file", "How it's reached"),
	aPiece(aRemote+": state", "What was last heard of it", "With what's on it"),
	aPiece(theApp+": lines", "Which remotes there are", "A line from the app to each"),
	aPiece("installed app: release", "The latest release", "As it was last asked for"),
	aPiece("installed app: blocked", "Whether it can update", "Whether this install can update itself"),
	aPiece("installed app: attempt", "The last try to update", "How it went"),
	aPiece("config: content", "The settings", "Whether it may update on its own"),
	{"automation: " + engine.HowItsRunsGo, "How their runs go ↗", "it waits for all of them", runstatus.Hint{Label: "How each " + edge.Noun + "'s runs go", Says: []string{workedOutThere + ". An update waits until none is running"}, Does: "Click to go there"}},
	aPiece(theApp+": what exists", "What exists", "Which "+edge.Nouns+" there are"),
	{aProvider + ": " + engine.ItsRow, "Each provider ↗", "with how much of it is used", runstatus.Hint{Label: "Each provider's row", Says: []string{"Worked out in Providers"}, Does: "Click to go there"}},
	{like: theApp + ": " + engine.WhatDayItIs},
	aPiece("stream: ticked", "The clock", "Its last tick"),
}

func rankOf(like string) int {
	at := slices.IndexFunc(inputsInOrder, func(w inWords) bool { return w.like == like })
	if at < 0 {
		return len(inputsInOrder)
	}
	return at
}

func (l *layout) inWords(in input) inWords {
	if at := rankOf(in.isLike()); at < len(inputsInOrder) {
		return inputsInOrder[at]
	}
	name := words.Capitalize(l.Says(in.name))
	if in.by != nil {
		name = words.Capitalize(in.by.Part)
	}
	return aPiece(in.isLike(), name, "Of "+thingOf(in.name))
}

func inputsOf(e *Evaluator) (inputs []input) {
	for _, h := range e.Hears {
		inputs = append(inputs, input{h.Name, h})
	}
	for _, p := range e.State {
		inputs = append(inputs, input{p, nil})
	}
	return inputs
}

func (l *layout) listensTo(e *Evaluator) (all []heard) {
	inputs, remotes := inputsOf(e), map[string]bool{}
	for _, in := range inputs {
		if in.kind() == aRemote {
			remotes[thingOf(in.name)] = true
		}
	}
	fewRemotes := len(remotes) <= mostRemotes
	slices.SortStableFunc(inputs, func(a, b input) int {
		if a.kind() == aRemote && b.kind() == aRemote && fewRemotes {
			return cmp.Or(cmp.Compare(thingOf(a.name), thingOf(b.name)), cmp.Compare(rankOf(a.isLike()), rankOf(b.isLike())))
		}
		return cmp.Or(cmp.Compare(rankOf(a.isLike()), rankOf(b.isLike())), cmp.Compare(a.name, b.name))
	})
	together := func(a, b input) bool {
		return a.kind() == b.kind() && (forEachADot(a) && a.isLike() == b.isLike() || a.kind() == aRemote && !fewRemotes && a.by == nil && b.by == nil)
	}
	for len(inputs) > 0 {
		n := 1
		for n < len(inputs) && together(inputs[0], inputs[n]) {
			n++
		}
		all = append(all, l.heardAs(inputs[:n], e))
		inputs = inputs[n:]
	}
	return all
}

func forEachADot(in input) bool { return in.kind() == string(Automations) || in.kind() == aProvider }

func (l *layout) heardAs(inputs []input, by *Evaluator) heard {
	in, t := inputs[0], l.things[thingOf(inputs[0].name)]
	w := l.inWords(in)
	switch {
	case forEachADot(in):
		return l.aDotForEach(w, inputs)
	case len(inputs) > 1:
		return l.heardOfThemAll(inputs)
	case in.by == nil:
		if in.kind() == aRemote && !slices.Contains(by.Hears, t.its(engine.TheStatus)) {
			w.name = "What was heard of " + t.Name
			w.hint.Label = w.name
		}
		return heard{name: w.name, height: hearsAThing, draw: func(x, y float64) {
			l.disc(mark{FollowedMark: runstatus.FollowedMark{Key: in.name, Kind: state, Hint: w.hint}, pieces: []string{in.name}}, x, y, 4)
		}}
	case in.by == l.day:
		return l.theDay()
	case in.by == l.core.its(engine.WithTheRemotes):
		return l.theAppsStatus("The app's status ↗", "with the remotes", 25, 16, 90, runstatus.Hint{Label: engine.WithTheRemotes, Says: []string{"Setup is worked out from it alone"}})
	case in.by.Part == engine.TheStatus:
		return heard{name: t.Name + "'s status ↗", height: 42, draw: func(x, y float64) { l.statusElsewhere(in.by.Of, x, y, 7) }}
	}
	return heard{name: w.name, height: hearsAThing, draw: func(x, y float64) { l.mini(mark{evaluators: []*Evaluator{in.by}}, x, y, 1) }}
}

func (l *layout) theDay() heard {
	return heard{name: "The clock", height: 38, left: 132, draw: func(x, y float64) {
		l.disc(mark{FollowedMark: runstatus.FollowedMark{Key: l.Tick, Kind: state}, pieces: []string{l.Tick}}, x-132, y, 4)
		l.pill(mark{evaluators: []*Evaluator{l.day}}, x-50, y, l.day.Part, sized{size: textSize})
	}}
}

func (l *layout) whatSendsThem() heard {
	hint := runstatus.Hint{Label: "Status", Says: []string{"Sends one when something turns red, and when it's well again"}}
	if c := l.causeOf(l.shown); c != nil {
		hint.Ran = fmt.Sprintf("Sent the one shown for %s, %s, at %s", c.Name, c.What, c.At)
	}
	return l.theAppsStatus("Status ↗", "when something turns red", 17, 0, 66, hint)
}

func (l *layout) theAppsStatus(name, says string, radius, shift, height float64, hint runstatus.Hint) heard {
	press := l.to(engine.EndStatus)
	whole := l.core.its(engine.WithTheRemotes)
	return heard{name: name, says: says, height: height, left: radius*2 + shift/2, draw: func(x, y float64) {
		hint.Does = "Click for its graph"
		l.circle(mark{FollowedMark: runstatus.FollowedMark{Dashed: true, Health: whole.Health, Press: &press, Hint: hint}, evaluators: []*Evaluator{whole}, inFull: engine.EndStatus}, x-shift, y, radius)
	}}
}

func (l *layout) aDotForEach(w inWords, inputs []input) heard {
	per, left := 6, 78.0
	if l.tall {
		per, left = 7, 90
	}
	lines := (len(inputs) + per - 1) / per
	return heard{name: w.name, says: w.says, height: max(46, float64(lines)*dotStep+26), left: left, draw: func(x, y float64) {
		wide, high := float64(min(per, len(inputs)))*dotStep+8, float64(lines)*dotStep+8
		m := mark{FollowedMark: runstatus.FollowedMark{Key: w.like, Kind: box, X: x - wide/2 + 6, Y: y, Width: wide, Height: high, Radius: rounded(6), Colour: "paper", Hint: w.hint}, many: true}
		for _, in := range inputs {
			if in.by == nil {
				m.pieces = append(m.pieces, in.name)
			} else {
				there := engine.EndStatus
				if in.by.Part == engine.ItsRow {
					there = engine.EndProviders
				}
				press := l.to(there)
				m.evaluators, m.Dashed, m.Press, m.inFull = append(m.evaluators, in.by), true, &press, there
			}
		}
		l.put(m)
		for i, in := range inputs {
			dot := mark{FollowedMark: runstatus.FollowedMark{Key: in.name, Kind: state, Width: 5.2, Height: 5.2}, pieces: []string{in.name}}
			switch {
			case in.by != nil:
				dot = mark{FollowedMark: runstatus.FollowedMark{Key: in.name, Kind: evaluator, Width: 8, Height: 4.4}, evaluators: []*Evaluator{in.by}}
			case in.isLike() == theyWait && l.Waiting[l.things[thingOf(in.name)].Name]:
				dot.Kind, dot.Health = status, runstatus.HealthAttention
			}
			dot.Of, dot.inside = w.like, true
			dot.X = m.X - wide/2 + 4 + (float64(i%per)+.5)*dotStep
			dot.Y = m.Y - high/2 + 4 + (float64(i/per)+.5)*dotStep
			l.put(dot)
		}
	}}
}

func (l *layout) heardOfThemAll(inputs []input) heard {
	of, pieces := map[string]bool{}, []string{}
	for _, in := range inputs {
		of[thingOf(in.name)], pieces = true, append(pieces, in.name)
	}
	return heard{name: "What was heard of them", height: hearsAThing, draw: func(x, y float64) {
		l.port(mark{FollowedMark: runstatus.FollowedMark{Key: "heard of the remotes", Hint: runstatus.Hint{Label: fmt.Sprintf("What was last heard of %d remotes", len(of))}}}, x, y, 16, pieces)
	}}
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
	shows, high, total := l.shows(g.word), l.endHeight(g.word), 0.0
	all := l.listensTo(shows)
	sent := g.word == engine.EndNotifications && slices.Contains(l.core.its(engine.WithTheRemotes).Tells, engine.NotifiesOfTheStatus)
	if sent {
		all = slices.Insert(all, 0, l.whatSendsThem())
	}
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
			return route{points: routes.Bent(9, from.right(), at{X: w - 18, Y: from.Y}, at{X: w - 18, Y: middle}, to.right())}
		}
		return route{points: straight(from.right(), to.left())}
	})
	l.link(only, end, shows, func() route {
		if l.tall {
			return route{points: routes.Plain(at{X: only.X, Y: only.Y + 14}, at{X: only.X, Y: end.Y - high/2})}
		}
		return route{points: straight(only.right(), end.left())}
	})
	if sent {
		from, to := l.named[theCircle], l.named[noticesKept]
		l.causes(from, to, routes.Plain(at{X: to.X, Y: from.Y + 22}, at{X: to.X, Y: to.Y - 7}))
	}
	if !l.tall {
		l.heading("What it listens to", "", x.mark-60, nil)
		l.heading("One evaluator", "its own", x.only, nil)
		l.heading("What you see", "", x.end, nil)
	}
	l.drawnWide, l.drawnTo = w, max(y, endY+high/2)+8
}
