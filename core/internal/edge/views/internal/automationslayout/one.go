package automationslayout

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/lettering"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/routes"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	lineHigh, smallLineHigh = 14.0, 13.0
	nameLineHigh            = 15.0
	streamsApart            = 38.0
)

type trigger struct {
	*Trigger
	key         string
	size, high  float64
	top, y      float64
	lets, below []string
	main        bool
	press       *runstatus.FollowedAsked
}

type hook struct {
	*Hook
	key, action      string
	triggers         []*trigger
	jobs             []*Job
	does, returns    []string
	high, actionHigh float64
	y, middle        float64
	heard            []*heard
}

type heard struct {
	stream   string
	triggers []*trigger
}

func (h *heard) y() float64 { return (h.triggers[0].y + h.triggers[len(h.triggers)-1].y) / 2 }

type opened struct {
	*drawing
	of                         *Automation
	streamsX, streamsTo        float64
	x, width, wall             float64
	actionWidth, actionX, rail float64
	textX, funnel, room        float64
	hooks                      []*hook
	top, bottom, lane          float64
}

func (d *drawing) oneAutomation(a *Automation) {
	o := &opened{drawing: d, of: a, top: 10, streamsX: 16, streamsTo: 147 + d.more*.12, x: 180 + d.more*.17, width: 312 + d.more*.28, wall: 524 + d.more*.5,
		actionWidth: min(150, 132+d.more*.05), funnel: 22, lane: d.width - 24}
	inset := 10.0
	if d.narrow {
		o.streamsX, o.streamsTo, o.x, o.width, o.wall, o.actionWidth, o.funnel, inset = 8, 90, 106, d.width-138, 10, 106, 12, 7
	}
	o.actionX, o.rail, o.textX = o.x+o.width-o.actionWidth-inset, o.x+9, o.x+18
	o.room = o.actionX - o.funnel - o.textX

	stands := lettering.Wrapped(a.Stands, smallTextSize, o.width-26)
	stands = stands[:min(2, len(stands))]
	head := 34 + lineHigh*float64(len(stands))
	o.eachHook(o.top + head + 4)
	line := max(leastHigh, d.wholeLineHigh()-overHigh)
	d.Width, d.Height = d.width, max(d.height, o.bottom+12)
	switch {
	case d.narrow:
		d.Height = max(d.height, o.bottom+28+line+10)
	case d.isOpen(wholeLine):
		d.Height = max(d.Height, line+overHigh+24)
	}
	o.head(stands)

	enters := max(o.top+leastHigh/2, min(d.height-12-leastHigh/2, o.hooks[0].middle))
	if d.narrow {
		d.dispatcher(placed{x: o.wall, width: d.width - 20, from: o.bottom + 28, to: d.Height - 10, above: o.lane})
	} else {
		d.dispatcher(placed{x: o.wall, width: d.width - 14 - o.wall, from: o.top, to: d.Height - 12, in: enters})
	}
	for _, h := range o.hooks {
		o.hook(h, enters)
	}
	o.streams()
	d.heading((o.streamsX+o.streamsTo)/2, "Streams", "where events come from")
	d.heading(o.x+o.width/2, "Its hooks", "triggers let an event in, the action returns a job")
	d.heading((o.wall+d.width-14)/2, "Dispatcher", "runs the jobs")
}

func (o *opened) head(stands []string) {
	a, size := o.of, 14.0
	o.icon(a.Icon, o.x+9, o.top+12, 17, second, "")
	o.write(o.x+24, o.top+12, runstatus.FollowedText{Text: lettering.Cut(a.Name, size*lettering.Bold, o.width-50), Size: size, Bold: true})
	o.health(o.x+o.width-9, o.top+12, 5, a.Health, runstatus.FollowedMark{Key: "health of " + a.Name, Of: inlet})
	tone := second
	if a.Health == runstatus.HealthError {
		tone = failing
	}
	for i, s := range stands {
		o.write(o.x+1, o.top+33+lineHigh*float64(i), runstatus.FollowedText{Text: s, Size: smallTextSize, Tone: tone})
	}
}

func (o *opened) triggersOf(h *Hook) (each []*trigger) {
	if h.Folds && !o.isOpen(h.Key) {
		lets, stream := "something about it changed", h.Triggers[0].Stream
		says := []string{"Any of these:"}
		for _, t := range h.Triggers {
			says = append(says, t.LetsIn)
		}
		return []*trigger{{Trigger: &Trigger{Key: folded, Stream: stream, LetsIn: lets, Says: says, Below: []string{count(len(h.Triggers), "show its trigger", "show its %d triggers")}}, main: true, press: o.opens(h.Key)}}
	}
	for _, t := range h.Triggers {
		each = append(each, &trigger{Trigger: t, main: !h.Folds})
	}
	if h.Folds {
		each = append(each, &trigger{Trigger: &Trigger{Key: "fewer", LetsIn: "Show one line"}, press: o.closes(h.Key)})
	}
	return each
}

func (o *opened) eachHook(from float64) {
	need := 0.0
	for _, is := range o.of.Hooks {
		h := &hook{Hook: is, key: "hook " + is.Key, action: "action " + is.Key, jobs: o.jobs(func(j *Job) bool { return j.Of == o.of.Name && j.Hook == is.Key })}
		h.triggers = o.triggersOf(is)
		inside := 0.0
		for _, t := range h.triggers {
			o.measure(h, t)
			inside += t.high
		}
		h.does = lettering.Wrapped(is.Does, textSize*lettering.Bold, o.actionWidth-32)
		for _, s := range is.Returns {
			h.returns = append(h.returns, lettering.Wrapped(s, tinyTextSize, o.actionWidth-14)...)
		}
		h.actionHigh = nameLineHigh*float64(len(h.does)) + smallLineHigh*float64(len(h.returns)) + 13
		h.high = max(inside, h.actionHigh) + 16
		need += h.high
		o.hooks = append(o.hooks, h)
	}
	between := 10.0
	if !o.narrow {
		between = max(10, min(24, (o.height-12-from-need)/float64(len(o.hooks))))
	}
	down := from
	for _, h := range o.hooks {
		h.y, h.middle = down, down+h.high/2
		inside := 0.0
		for _, t := range h.triggers {
			inside += t.high
		}
		y := h.middle - inside/2
		for _, t := range h.triggers {
			t.top, t.y = y, y+(t.high-lineHigh*float64(len(t.lets))-smallLineHigh*float64(len(t.below)))/2+lineHigh/2
			y += t.high
			h.hears(t)
		}
		o.bottom = down + h.high
		down = o.bottom + between
	}
}

func (o *opened) measure(h *hook, t *trigger) {
	t.key, t.size = "trigger "+h.Key+"/"+t.Key, smallTextSize
	pad := 4.0
	if t.main {
		if t.size, pad = textSize, 12; o.narrow {
			t.size = 11.5
		}
	}
	t.lets = lettering.Wrapped(t.LetsIn, t.size, o.room)
	for _, s := range t.Below {
		t.below = append(t.below, lettering.Wrapped(s, tinyTextSize, o.room)...)
	}
	t.high = lineHigh*float64(len(t.lets)) + smallLineHigh*float64(len(t.below)) + pad
}

func (h *hook) hears(t *trigger) {
	if t.Stream == "" {
		return
	}
	for _, s := range h.heard {
		if s.stream == t.Stream {
			s.triggers = append(s.triggers, t)
			return
		}
	}
	h.heard = append(h.heard, &heard{t.Stream, []*trigger{t}})
}

func (h *hook) isSetOffBy(t *trigger, j *Job) bool { return t.Key == folded || j.Trigger == t.Key }

func (o *opened) hook(h *hook, enters float64) {
	top := brightest(h.jobs)
	o.box(o.x, h.y, o.width, h.high, 11, runstatus.FollowedMark{Key: h.key, Under: true, Colour: paper, Outline: outlined})
	jobs := keysOf(h.jobs)
	for _, s := range h.heard {
		if len(s.triggers) > 1 {
			touches := []string{h.action, "stream " + s.stream}
			for _, t := range s.triggers {
				touches = append(touches, t.key)
			}
			first, last := s.triggers[0], s.triggers[len(s.triggers)-1]
			o.line("rail of "+h.Key+"<"+s.stream, first.key, last.key, routes.Plain(at{X: o.rail, Y: first.y}, at{X: o.rail, Y: last.y}), plainStroke(1.2, false), touches...)
		}
	}
	for _, t := range h.triggers {
		o.trigger(h, t)
	}

	y := h.middle - h.actionHigh/2
	action := runstatus.FollowedMark{Key: h.action, Colour: page, Outline: outlined, Hint: runstatus.Hint{Label: h.Does, Says: h.Says, With: append([]string{h.key}, jobs...)}}
	if top != nil {
		action.Outline = accent
	}
	o.box(o.actionX, y, o.actionWidth, h.actionHigh, 9, action)
	o.icon(h.Icon, o.actionX+14, y+14, 13, second, h.action)
	for i, s := range h.does {
		o.write(o.actionX+25, y+14+nameLineHigh*float64(i), runstatus.FollowedText{Text: s, Bold: true, Of: h.action})
	}
	for i, s := range h.returns {
		o.write(o.actionX+8, y+15+nameLineHigh*float64(len(h.does))+smallLineHigh*float64(i), runstatus.FollowedText{Text: s, Size: tinyTextSize, Tone: second, Of: h.action})
	}

	x := o.actionX + o.actionWidth
	points := curve(x, h.middle, o.wall-3, enters)
	if o.narrow {
		points = routes.Bent(7, at{X: x, Y: h.middle}, at{X: max(x, o.lane), Y: h.middle}, at{X: max(x, o.lane), Y: o.bottom + 25})
	}
	touches := append([]string{h.action}, jobs...)
	for _, t := range h.triggers {
		if t.Stream != "" {
			touches = append(touches, t.key)
		}
	}
	for _, s := range h.heard {
		touches = append(touches, "stream "+s.stream)
	}
	o.line("jobs of "+h.Key, h.action, inlet, points, o.strokeOf(nil, top, plainStroke(1.2, false)), touches...)
}

func (o *opened) trigger(h *hook, t *trigger) {
	hint := runstatus.Hint{Label: t.LetsIn, Says: t.Says, With: []string{h.key}}
	of := t.key
	if t.press != nil {
		if hint.Does = "Click for each of its triggers"; t.Stream == "" {
			hint.Does = "Click to fold them up"
		}
	}
	its := slices.DeleteFunc(slices.Clone(h.jobs), func(j *Job) bool { return !h.isSetOffBy(t, j) })
	hint.With = append(hint.With, keysOf(its)...)
	defer func() {
		o.box(o.x+1, t.top, o.actionX-o.x-4, t.high, 6, runstatus.FollowedMark{Key: t.key, Press: t.press, Hint: hint})
	}()
	if t.Stream == "" {
		o.write(o.textX, t.y, runstatus.FollowedText{Text: t.LetsIn, Size: tinyTextSize, Tone: accent, Of: of})
		return
	}
	j, stream := brightest(its), o.stream(t.Stream)
	for i, s := range t.lets {
		text := runstatus.FollowedText{Text: s, Size: t.size, Of: of}
		if j == nil && !t.main {
			text.Tone = second
		}
		o.write(o.textX, t.y+lineHigh*float64(i), text)
	}
	for i, s := range t.below {
		text := runstatus.FollowedText{Text: s, Size: tinyTextSize, Tone: second, Of: of}
		if t.press != nil {
			text.Tone = accent
		}
		o.write(o.textX, t.y+lineHigh*float64(len(t.lets)-1)+14+smallLineHigh*float64(i), text)
	}
	ring := runstatus.FollowedMark{Key: t.key + " hears", Of: t.key, Colour: paper, Outline: third}
	switch {
	case stream.fails():
		ring.Outline = failing
	case j != nil:
		ring.Colour, ring.Outline = accent, accent
	}
	o.disc(o.rail, t.y, 3.6, ring)

	touches := append([]string{t.key, h.action}, keysOf(its)...)
	for _, s := range h.heard {
		if along := s.y(); s.stream == t.Stream && along != t.y {
			as := o.strokeOf(nil, j, plainStroke(1.2, false))
			as.Unseen = j == nil
			o.line("along "+h.Key+"/"+t.Key, t.key, t.key, routes.Plain(at{X: o.rail, Y: along}, at{X: o.rail, Y: t.y}), as, touches...)
		}
	}
	from := o.textX + lettering.Width(t.lets[0], t.size) + 6
	bend := max(from, o.actionX-o.funnel)
	middle := (bend + o.actionX) / 2
	points := routes.Plain(at{X: from, Y: t.y}, at{X: bend, Y: t.y}, at{X: o.actionX, Y: h.middle})
	points[2].Bend = []at{{X: middle, Y: t.y}, {X: middle, Y: h.middle}}
	o.line("out of "+h.Key+"/"+t.Key, t.key, h.action, points, o.strokeOf(nil, j, plainStroke(1, !t.main)), touches...)
}

func (o *opened) streams() {
	type end struct {
		*hook
		*heard
	}
	type feed struct {
		*Stream
		ends []end
		y    float64
	}
	var feeds []*feed
	for _, h := range o.hooks {
		for _, s := range h.heard {
			at := slices.IndexFunc(feeds, func(f *feed) bool { return f.Name == s.stream })
			if at < 0 {
				at, feeds = len(feeds), append(feeds, &feed{Stream: o.stream(s.stream)})
			}
			feeds[at].ends = append(feeds[at].ends, end{h, s})
		}
	}
	size, textX, iconSize := 12.5, o.streamsX+24, 16.0
	if o.narrow {
		size, textX, iconSize = 11.5, o.streamsX+19, 14
	}
	room := o.streamsTo - 2 - textX
	for i, f := range feeds {
		for _, e := range f.ends {
			f.y += e.heard.y() / float64(len(f.ends))
		}
		if i > 0 {
			f.y = max(f.y, feeds[i-1].y+streamsApart)
		}
		key := "stream " + f.Name
		jobs := o.jobs(func(j *Job) bool { return j.Of == o.of.Name && j.Stream == f.Name })
		names := lettering.Wrapped(f.Name, size, room)
		names = names[:min(2, len(names))]
		says := f.Says
		switch {
		case f.fails():
			says = "failing"
		case o.narrow:
			says = ""
		}
		lines := float64(len(names) - 1)
		if says != "" {
			lines++
		}
		y := f.y - lines*7
		hint := runstatus.Hint{Label: f.Name, Says: f.Hint, With: keysOf(jobs)}
		o.icon(f.Icon, o.streamsX+8, y, iconSize, second, key)
		for i, s := range names {
			o.write(textX, y+lineHigh*float64(i), runstatus.FollowedText{Text: s, Size: size, Of: key})
		}
		text := runstatus.FollowedText{Text: lettering.Cut(says, tinyTextSize, room), Size: tinyTextSize, Tone: second, Of: key}
		if f.fails() {
			text.Tone = failing
		}
		o.write(textX, y+lineHigh*float64(len(names)), text)
		for _, e := range f.ends {
			its := slices.DeleteFunc(slices.Clone(jobs), func(j *Job) bool { return j.Hook != e.Key })
			hint.With = append(hint.With, e.key)
			touches := append(keysOf(its), key, e.action)
			for _, t := range e.heard.triggers {
				hint.With, touches = append(hint.With, t.key), append(touches, t.key)
			}
			o.line("into "+f.Name+">"+e.Key, key, e.heard.triggers[0].key, curve(o.streamsTo+3, f.y, o.rail, e.heard.y()), o.strokeOf(f.Stream, brightest(its), plainStroke(1.2, false)), touches...)
		}
		o.box(o.streamsX-4, f.y-streamsApart/2+1, o.streamsTo-o.streamsX+2, streamsApart-2, 6, runstatus.FollowedMark{Key: key, Hint: hint})
		o.outOf(f.Stream, o.streamsTo, f.y, 24, len(jobs) > 0)
	}
}
