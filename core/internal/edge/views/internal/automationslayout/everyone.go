package automationslayout

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/lettering"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const folded = "folded"

type row struct {
	*Automation
	y    float64
	jobs []*Job
}

func (r *row) key() string { return "automation " + r.Name }

type everyone struct {
	*drawing
	top, foot                    float64
	streamsTo, rowsX, port, wall float64
	pitch                        float64
	rows, rest                   []*row
	restY, enters                float64
	fewer                        bool
}

func (d *drawing) everyAutomation() {
	rowsHigh := 29.0
	if d.narrow {
		rowsHigh = 42
	}
	if d.isOpen(wholeLine) {
		d.height = max(d.height, d.wholeLineHigh()+24)
	}
	high := d.height
	if d.isOpen(everyOne) {
		high = max(high, rowsHigh*float64(len(d.Automations)+1)+30)
	}
	d.Width, d.Height, d.Stays = d.width, high, high-d.height
	e := &everyone{drawing: d, top: 10, foot: high - 12, fewer: high > d.height,
		streamsTo: 158 + d.more*.1, rowsX: 226 + d.more*.2, port: 450 + d.more*.42, wall: 494 + d.more*.5}
	if d.narrow {
		e.top, e.rowsX, e.port, e.wall = 8, 10, d.width-184, d.width-164
	}
	e.fold()
	e.eachRow()
	e.jobsGo()
	if !d.narrow {
		e.streams()
	}
}

func (e *everyone) streamsHeard() (each []*Stream) {
	for _, s := range e.Streams {
		if !s.ToAll && slices.ContainsFunc(e.Automations, func(a *Automation) bool { return a.hears(s.Name) }) {
			each = append(each, s)
		}
	}
	return each
}

func (e *everyone) fold() {
	each := e.streamsHeard()
	for _, a := range e.Automations {
		e.rows = append(e.rows, &row{Automation: a, jobs: e.jobs(func(j *Job) bool { return j.Of == a.Name })})
	}
	place := func(r *row) int { return slices.IndexFunc(each, func(s *Stream) bool { return s.Name == r.stream() }) }
	slices.SortStableFunc(e.rows, func(a, b *row) int { return place(a) - place(b) })

	least := 28.0
	if e.narrow {
		least = 40
	}
	if fit := int((e.foot - e.top) / least); len(e.rows) > fit {
		first := slices.Clone(e.rows)
		slices.SortStableFunc(first, func(a, b *row) int {
			switch {
			case a.isWell() == b.isWell():
				return 0
			case b.isWell():
				return -1
			}
			return 1
		})
		first = first[:max(0, fit-1)]
		e.rest = slices.DeleteFunc(slices.Clone(e.rows), func(r *row) bool { return slices.Contains(first, r) })
		e.rows = slices.DeleteFunc(e.rows, func(r *row) bool { return !slices.Contains(first, r) })
	}
}

func (e *everyone) eachRow() {
	n := max(1, len(e.rows))
	if len(e.rest) > 0 || e.fewer {
		n = len(e.rows) + 1
	}
	most := 74.0
	if e.narrow {
		most = 62
	}
	e.pitch = min(most, (e.foot-e.top)/float64(n))
	start := e.top
	if !e.narrow {
		start += max(0, min(14, (e.foot-e.top-e.pitch*float64(n))/2))
	}
	for i, r := range e.rows {
		r.y = start + e.pitch*(float64(i)+.5)
		e.row(r)
	}
	e.restY = start + e.pitch*(float64(n)-.5)
	if e.enters = (start + e.pitch/2 + e.restY) / 2; e.Stays > 0 {
		e.enters = e.top + e.height/2
	}
	switch {
	case len(e.rest) > 0:
		e.theRest()
	case e.fewer:
		e.foldRow("Show fewer", "", "Those with nothing going on fold up again", "", e.closes(everyOne))
	case len(e.rows) == 0:
		e.write(e.rowsX, e.restY, runstatus.FollowedText{Text: "No automations yet", Size: nameSize, Tone: second})
	}
}

func (e *everyone) spot(key string, y float64, r runstatus.FollowedRow) {
	r.Key, r.X, r.Y, r.Width, r.Height = key, e.rowsX-6, y-e.pitch/2+1, e.wall-e.rowsX-2, e.pitch-2
	e.Rows = append(e.Rows, r)
}

func (e *everyone) row(r *row) {
	key, size := r.key(), min(17, e.pitch*.6)
	x, twoLines := e.rowsX+size+8, e.pitch >= 38
	room, says := e.port-14-x, r.Runs
	if !r.isWell() || r.isOff() {
		says = r.Stands
	}
	hint := runstatus.Hint{Label: r.Name, Says: []string{r.Runs}, Does: "Click for its own graph", With: keysOf(r.jobs)}
	if r.Stands != r.Runs {
		hint.Says = append(hint.Says, r.Stands)
	}
	e.spot(key, r.y, runstatus.FollowedRow{Press: e.goesTo(r.Name), Hint: hint})
	name, under := runstatus.FollowedText{Size: textSize, Of: key}, runstatus.FollowedText{Size: smallTextSize, Tone: second, Of: key}
	if r.isOff() {
		name.Tone = second
	}
	if r.Health == runstatus.HealthError {
		under.Tone = failing
	}
	if twoLines {
		name.Size = nameSize
		name.Text, under.Text = lettering.Cut(r.Name, nameSize, room), lettering.Cut(says, smallTextSize, room)
		e.icon(r.Icon, e.rowsX+size/2, r.y-7, size, second, key)
		e.write(x, r.y-7, name)
		e.write(x, r.y+9, under)
	} else {
		name.Text = lettering.Cut(r.Name, textSize, room)
		e.icon(r.Icon, e.rowsX+size/2, r.y, size, second, key)
		e.write(x, r.y, name)
		if after := lettering.Width(name.Text, textSize) + 8; room-after > 34 {
			under.Text = lettering.Cut(says, smallTextSize, room-after)
			e.write(x+after, r.y, under)
		}
	}
	e.health(e.port, r.y, 5, r.Health, runstatus.FollowedMark{Key: "health of " + r.Name, Row: key})
}

func (e *everyone) theRest() {
	jobs, running, worst := e.jobsOfRest(), 0, runstatus.HealthNone
	for _, r := range e.rest {
		worst = runstatus.Worse(worst, r.Health)
	}
	for _, j := range jobs {
		if j.Stands == engine.Running {
			running++
		}
	}
	doing := "nothing going on"
	switch waiting := len(jobs) - running; {
	case running > 0 && waiting > 0:
		doing = count(running, "1 running", "%d running") + ", " + count(waiting, "1 waiting", "%d waiting")
	case running > 0:
		doing = count(running, "1 running", "%d running")
	case waiting > 0:
		doing = count(waiting, "1 waiting", "%d waiting")
	}
	e.foldRow(count(len(e.rest), "1 more", "%d more"), doing, "Theirs: "+doing, "Click to see all of them", e.opens(everyOne))
	e.health(e.port, e.restY, 5, worst, runstatus.FollowedMark{Key: "health of " + folded, Row: folded})
}

func (e *everyone) foldRow(label, more, says, does string, press *runstatus.FollowedAsked) {
	e.spot(folded, e.restY, runstatus.FollowedRow{Press: press, Arrow: &at{X: e.rowsX + 8, Y: e.restY}, Open: more == "", Hint: runstatus.Hint{Label: label, Says: []string{says}, Does: does}})
	e.write(e.rowsX+25, e.restY, runstatus.FollowedText{Text: label, Of: folded})
	if !e.narrow {
		e.write(e.rowsX+25+lettering.Width(label, textSize)+8, e.restY, runstatus.FollowedText{Text: more, Size: smallTextSize, Tone: second, Of: folded})
	}
}

func (e *everyone) jobsGo() {
	seenFoot, margin := e.height-12, 14.0
	if e.narrow {
		margin = 8
	}
	enters := max(e.top+leastHigh/2, min(seenFoot-leastHigh/2, e.enters))
	e.stays = e.Stays > 0
	e.dispatcher(placed{x: e.wall, width: e.width - margin - e.wall, from: e.top, to: seenFoot, in: enters})
	e.heading(e.wall+(e.width-margin-e.wall)/2, "Dispatcher", "runs the jobs")
	e.heading((e.rowsX+e.port)/2, "Automations", "their hooks return jobs")
	e.stays = false
	goes := func(name, row string, y float64, jobs []*Job, off bool) {
		points := curve(e.port, y, e.wall-3, enters)
		if e.Stays > 0 {
			points = staying(points, 1)
		}
		e.line("jobs of "+name, "health of "+name, inlet, points, e.strokeOf(nil, brightest(jobs), plainStroke(1.1, off)), append(keysOf(jobs), row)...)
	}
	for _, r := range e.rows {
		goes(r.Name, r.key(), r.y, r.jobs, r.isOff())
	}
	if len(e.rest) > 0 {
		goes(folded, folded, e.restY, e.jobsOfRest(), false)
	}
}

func (e *everyone) jobsOfRest() (jobs []*Job) {
	for _, r := range e.rest {
		jobs = append(jobs, r.jobs...)
	}
	return jobs
}

func (e *everyone) streams() {
	seenFoot := e.height - 12
	each := e.streamsHeard()
	ys := make([]float64, len(each))
	last := seenFoot - 138
	gap := min(52, (last-e.top-22)/float64(max(1, len(each)-1)))
	for i, s := range each {
		ys[i] = e.restY
		if own := slices.DeleteFunc(slices.Clone(e.rows), func(r *row) bool { return r.stream() != s.Name }); len(own) > 0 {
			ys[i] = (own[0].y + own[len(own)-1].y) / 2
		}
		if ys[i] = max(ys[i], e.top+22); i > 0 {
			ys[i] = max(ys[i], ys[i-1]+gap)
		}
	}
	for i := len(ys) - 1; i >= 0; i-- {
		if ys[i] = min(ys[i], last); i < len(ys)-1 {
			ys[i] = min(ys[i], ys[i+1]-gap)
		}
	}
	for i, s := range each {
		e.stream(s, ys[i], gap > 36)
	}
	e.stays = e.Stays > 0
	e.box(16, seenFoot-113, e.streamsTo-16, 1, 0, runstatus.FollowedMark{Key: "what every one hears", Colour: faint})
	e.write(16, seenFoot-98, runstatus.FollowedText{Text: "Every automation hears", Size: smallTextSize, Tone: second})
	e.stays = false
	y := seenFoot - 68
	for _, s := range e.Streams {
		if s.ToAll {
			e.stream(s, y, true)
			y += 46
		}
	}
	e.heading((16+e.streamsTo)/2, "Streams", "where events come from")
}

func (e *everyone) stream(s *Stream, y float64, twoLines bool) {
	key, room := "stream "+s.Name, e.streamsTo-54
	jobs := e.jobs(func(j *Job) bool { return j.Stream == s.Name })
	e.stays = e.Stays > 0
	hint := runstatus.Hint{Label: s.Name, Says: slices.Clone(s.Hint), With: keysOf(jobs)}
	if !s.ToAll {
		n := len(slices.DeleteFunc(slices.Clone(e.Automations), func(a *Automation) bool { return !a.hears(s.Name) }))
		hint.Says = append(hint.Says, count(n, "1 automation hears it", "%d automations hear it"))
	}
	high := 40.0
	if !twoLines {
		high = 24
	}
	e.box(12, y-high/2, e.streamsTo-20, high, 6, runstatus.FollowedMark{Key: key, Hint: hint})
	name, says := y, runstatus.FollowedText{Text: lettering.Cut(s.Brings, smallTextSize, room), Size: smallTextSize, Tone: second, Of: key}
	if s.fails() {
		says.Tone = failing
	}
	if twoLines {
		name = y - 7
		e.write(40, y+9, says)
	}
	e.icon(s.Icon, 24, name, 16, second, key)
	e.write(40, name, runstatus.FollowedText{Text: lettering.Cut(s.Name, 12.5, room), Size: 12.5, Of: key})
	e.outOf(s, e.streamsTo, y, 22, len(jobs) > 0)
	e.stays = false

	into := func(name, row string, rowY float64, jobs []*Job, off bool) {
		as := e.strokeOf(s, brightest(jobs), plainStroke(1.1, off))
		as.Unseen = s.ToAll && len(jobs) == 0
		points := curve(e.streamsTo+3, y, e.rowsX-8, rowY)
		if e.Stays > 0 {
			points = staying(points, 0)
		}
		e.line("into "+s.Name+">"+name, key, "health of "+name, points, as, append(keysOf(jobs), key, row)...)
	}
	own := func(of []*Job, r *row) []*Job {
		return slices.DeleteFunc(slices.Clone(of), func(j *Job) bool { return j.Of != r.Name })
	}
	for _, r := range e.rows {
		if s.ToAll || r.hears(s.Name) {
			into(r.Name, r.key(), r.y, own(jobs, r), r.isOff())
		}
	}
	var away []*Job
	heard := false
	for _, r := range e.rest {
		away, heard = append(away, own(jobs, r)...), heard || r.hears(s.Name)
	}
	if heard {
		into(folded, folded, e.restY, away, false)
	}
}

func (d *drawing) outOf(s *Stream, x, y, high float64, lit bool) {
	colour := third
	switch {
	case s.fails():
		colour = failing
	case lit:
		colour = accent
	}
	d.box(x-1.6, y-high/2, 3.2, high, 1.6, runstatus.FollowedMark{Key: "stream " + s.Name + " leaves", Of: "stream " + s.Name, Colour: colour})
}
