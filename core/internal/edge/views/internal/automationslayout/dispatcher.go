package automationslayout

import (
	"cmp"
	"slices"
	"sort"
	"strconv"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/lettering"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	groupHead, groupGap, footHigh, cardHigh = 26.0, 4.0, 44.0, 42.0
	shortCardHigh, overHigh, knownHigh      = 24.0, 24.0, 16.0
	cardGap, shortCardGap                   = 6.0, 3.0
	padAbove                                = 12.0
	leastHigh                               = padAbove + groupHead + cardHigh + 10 + footHigh

	inlet, box = "inlet", "dispatcher"
)

type look int

const (
	short look = iota
	plain
	full
)

func (j *Job) high(as look) float64 {
	switch {
	case as == short:
		return shortCardHigh
	case as == plain || len(j.Knows) == 0:
		return cardHigh
	}
	return cardHigh + 9 + knownHigh*float64(len(j.Knows))
}

func (as look) gap() float64 {
	if as == short {
		return shortCardGap
	}
	return cardGap
}

type group struct {
	title string
	jobs  []*Job
}

type looks struct{ own, others look }

type dispatcher struct {
	*drawing
	x, y, width, high float64
	pad               float64
	groups            []group
	looks             looks
}

func (d *drawing) isOwn(j *Job) bool { return d.Asked.Graph == "" || j.Of == d.Asked.Graph }

var titles = map[engine.Standing]string{engine.Running: "Running", engine.Starting: "Starting", engine.Queued: "Queue"}

func (d *drawing) groupsOfJobs() (groups []group) {
	place := map[string]int{}
	for i, a := range d.Automations {
		place[a.Name] = i
	}
	for _, stands := range []engine.Standing{engine.Running, engine.Starting, engine.Queued} {
		jobs := d.jobs(func(j *Job) bool { return j.Stands == stands || stands == engine.Queued && j.Stands == engine.Held })
		if stands == engine.Running {
			slices.SortStableFunc(jobs, func(a, b *Job) int {
				if own := d.isOwn(a); own != d.isOwn(b) {
					if own {
						return -1
					}
					return 1
				}
				return cmp.Compare(place[a.Of], place[b.Of])
			})
		}
		if len(jobs) > 0 {
			groups = append(groups, group{titles[stands], jobs})
		}
	}
	return groups
}

func (d *drawing) lookOf(l looks, j *Job) look {
	if d.isOwn(j) {
		return l.own
	}
	return l.others
}

func (d *drawing) footHigh() float64 {
	if d.EndedLast == nil {
		return 10
	}
	return footHigh
}

func (d *drawing) needs(l looks, groups []group, first int) float64 {
	high := padAbove + float64(len(groups))*(groupHead+groupGap) + d.footHigh()
	for _, g := range groups {
		for _, j := range g.jobs {
			if first--; first >= 0 {
				high += j.high(d.lookOf(l, j)) + d.lookOf(l, j).gap()
			}
		}
	}
	return high
}

const allOfThem = 1 << 30

func (d *drawing) wholeLineHigh() float64 {
	high := d.needs(d.bestLooks()[0], d.groupsOfJobs(), allOfThem)
	if d.isOpen(wholeLine) {
		high += overHigh
	}
	return high
}

func (d *drawing) bestLooks() []looks {
	if d.Asked.Graph != "" {
		return []looks{{full, short}, {plain, short}, {short, short}}
	}
	return []looks{{plain, plain}, {short, short}}
}

type placed struct {
	x, width     float64
	from, to, in float64
	above        float64
}

func (d *drawing) dispatcher(at placed) {
	is := &dispatcher{drawing: d, x: at.x, width: at.width, pad: 12, groups: d.groupsOfJobs()}
	if is.isNarrow() {
		is.pad = 7
	}
	all, room := 0, at.to-at.from
	for _, g := range is.groups {
		all += len(g.jobs)
	}
	each := d.bestLooks()
	is.looks = each[len(each)-1]
	for _, l := range each {
		if d.needs(l, is.groups, allOfThem) <= room {
			is.looks = l
			break
		}
	}
	fit := all
	if d.needs(is.looks, is.groups, all) > room {
		fit = sort.Search(all, func(n int) bool { return d.needs(is.looks, is.groups, n+1)+overHigh > room })
	}
	over := all - fit
	need := d.needs(is.looks, is.groups, fit)
	if over > 0 || d.isOpen(wholeLine) {
		need += overHigh
	}
	is.high = min(room, max(leastHigh, need))
	if is.y = at.from; at.above == 0 {
		is.y = max(at.from, min(at.in-leastHigh/2, at.to-is.high))
	}
	d.box(is.x, is.y, is.width, is.high, 11, runstatus.FollowedMark{Key: box, Of: inlet, Colour: paper, Outline: outlined})
	is.jobs(fit, over)
	is.foot()
	colour := third
	if len(d.jobs(d.isOwn)) > 0 {
		colour = accent
	}
	if at.above != 0 {
		d.box(at.above-13, is.y-1.6, 26, 3.2, 1.6, runstatus.FollowedMark{Key: inlet, Colour: colour})
	} else {
		d.box(is.x-1.6, at.in-13, 3.2, 26, 1.6, runstatus.FollowedMark{Key: inlet, Colour: colour})
	}
}

func (is *dispatcher) isNarrow() bool { return is.width < 190 }

func (is *dispatcher) jobs(fit, over int) {
	if len(is.groups) == 0 {
		x, y := is.x+is.width/2, is.y+(is.high-is.footHigh())/2
		is.write(x, y-8, runstatus.FollowedText{Text: "Nothing runs", Align: center, Tone: second})
		is.write(x, y+10, runstatus.FollowedText{Text: "Nothing waits", Align: center, Tone: second})
		return
	}
	down, left := is.y+padAbove, fit
	for _, g := range is.groups {
		if left <= 0 {
			break
		}
		key := "head " + g.title
		is.box(is.x+is.pad+2, down+2, is.width-2*is.pad-4, 14, 0, runstatus.FollowedMark{Key: key, Of: inlet})
		is.write(is.x+is.pad+2, down+9, runstatus.FollowedText{Text: g.title, Size: smallTextSize, Bold: true, Tone: second, Of: key})
		down += groupHead
		for _, j := range g.jobs {
			if left--; left < 0 {
				break
			}
			as := is.lookOf(is.looks, j)
			is.card(j, down, as)
			down += j.high(as) + as.gap()
		}
		down += groupGap
	}
	switch label := count(over, "1 more waits", "%d more wait"); {
	case over > 0:
		is.over(down, label, "The last in line", "Click for the whole line", is.opens(wholeLine))
	case is.isOpen(wholeLine):
		is.over(down, "Show fewer", "", "", is.closes(wholeLine))
	}
}

func (is *dispatcher) over(y float64, label, says, does string, press *runstatus.FollowedAsked) {
	m := runstatus.FollowedMark{Key: "over", Of: inlet, Press: press, Hint: runstatus.Hint{Label: label, Does: does}}
	if says != "" {
		m.Says = []string{says}
	}
	is.box(is.x+is.pad, y-2, is.width-2*is.pad, overHigh, 6, m)
	x, _ := is.columns()
	is.write(is.x+is.pad+x, y+9.5, runstatus.FollowedText{Text: label, Size: 11.5, Tone: accent, Of: "over"})
}

func (is *dispatcher) columns() (text, disc float64) {
	if is.isNarrow() {
		return 27, 13
	}
	return 33, 17
}

func (is *dispatcher) card(j *Job, y float64, as look) {
	key, own, runs := jobKey(j), is.isOwn(j), j.Stands == engine.Running
	x, width, high := is.x+is.pad, is.width-2*is.pad, j.high(as)
	card := runstatus.FollowedMark{Key: key, Colour: page, Outline: faint, Press: is.goesTo(j.Of), Hint: runstatus.Hint{Label: j.Of, Says: append([]string{j.Why}, j.Says...)}}
	tone := third
	if own {
		tone = accent
		switch j.Stands {
		case engine.Running:
			card.Colour, card.Outline = soft, accent
		case engine.Starting:
			card.Outline = accent
		}
	}
	if card.Dashed = j.Stands == engine.Starting; card.Press != nil {
		card.Does = "Click for its own graph"
	}
	is.box(x, y, width, high, 8, card)

	tx, dx := is.columns()
	middle, radius := y+21, 8.0
	if as == short {
		middle, radius = y+high/2, 6.5
	}
	is.sign(j, x+dx, middle, radius, tone)

	side, room := "", width-tx-6
	switch {
	case is.isNarrow():
	case j.Stands == engine.Held:
		side = "held"
	case j.Since != "":
		side = "since " + j.Since
	}
	if side != "" {
		room -= lettering.Width(side, tinyTextSize) + 8
	}
	line := middle + .5
	if as != short {
		line = y + 14
	}
	sideTone := second
	if runs && own {
		sideTone = accent
	}
	is.write(x+width-8, line, runstatus.FollowedText{Key: key + " since", Text: side, Size: tinyTextSize, Align: right, Tone: sideTone, Of: key})
	if as == short {
		t := runstatus.FollowedText{Text: lettering.Cut(j.Of, 11.5, room), Size: 11.5, Of: key}
		if !own {
			t.Tone = second
		}
		is.write(x+tx, line, t)
		return
	}
	is.write(x+tx, line, runstatus.FollowedText{Text: lettering.Cut(j.Of, textSize*lettering.Bold, room), Bold: true, Of: key})
	why := j.Why
	if is.isNarrow() && j.Stands == engine.Held {
		why = "Held"
	}
	is.write(x+tx, y+29, runstatus.FollowedText{Text: lettering.Cut(why, smallTextSize, width-tx-6), Size: smallTextSize, Tone: second, Of: key})
	if as == full && len(j.Knows) > 0 {
		is.known(j, x, y+cardHigh, width)
	}
}

func (is *dispatcher) sign(j *Job, x, y, radius float64, tone string) {
	key := jobKey(j)
	sign := runstatus.FollowedMark{Key: key + " sign", Of: key, Colour: paper, Outline: tone, Dashed: j.Stands == engine.Held}
	if j.Stands == engine.Running {
		sign.Colour, sign.Outline = tone, ""
	}
	is.disc(x, y, radius, sign)
	switch {
	case j.Stands == engine.Running:
		is.icon(edge.IconPlay, x+.4, y, radius*1.35, onAccent, key)
	case j.Stands == engine.Starting:
		is.disc(x, y, 3, runstatus.FollowedMark{Key: key + " starts", Of: key, Colour: tone})
	case j.Place > 0:
		size := 10.0
		if j.Place > 9 {
			size = 8.5
		}
		is.write(x, y+.5, runstatus.FollowedText{Key: key + " place", Text: strconv.Itoa(j.Place), Size: size, Bold: true, Align: center, Tone: tone, Of: key})
	}
}

func (is *dispatcher) known(j *Job, x, y, width float64) {
	key := jobKey(j)
	rule := runstatus.FollowedMark{Key: key + " rule", Of: key, Colour: faint}
	if j.Stands == engine.Running {
		rule.Colour, rule.Pale = accent, true
	}
	is.box(x+10, y, width-20, 1, 0, rule)
	for i, k := range j.Knows {
		row := y + 13 + knownHigh*float64(i)
		is.write(x+12, row, runstatus.FollowedText{Text: k.What, Size: tinyTextSize, Tone: second, Of: key})
		is.write(x+76, row, runstatus.FollowedText{Text: lettering.Shortened(k.Is, smallTextSize, width-82), Size: smallTextSize, Of: key})
	}
}

func (is *dispatcher) foot() {
	if is.EndedLast == nil {
		return
	}
	x, y, width := is.x+is.pad, is.y+is.high-footHigh, is.width-2*is.pad
	const key = "ended last"
	is.box(x, y-.5, width, 1, 0, runstatus.FollowedMark{Key: key, Colour: faint})
	is.write(x+2, y+14, runstatus.FollowedText{Text: "Ended last", Size: smallTextSize, Tone: second, Of: key})
	is.health(x+6, y+30, 3.6, is.EndedLast.Health, runstatus.FollowedMark{Key: key + " went", Of: key})
	room := width - 20
	if !is.isNarrow() {
		is.write(x+width-3, y+30, runstatus.FollowedText{Text: is.EndedLast.At, Size: smallTextSize, Align: right, Tone: third, Of: key})
		room -= lettering.Width(is.EndedLast.At, smallTextSize) + 6
	}
	is.write(x+15, y+30, runstatus.FollowedText{Text: lettering.Cut(is.EndedLast.Of, 11.5, room), Size: 11.5, Of: key})
}
