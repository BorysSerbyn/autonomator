package automationslayout

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/routes"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/tenths"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	page, paper, faint, soft, accent, third, failing = "page", "paper", "faint", "soft", "accent", "third", "error"
	outlined                                         = "line"
	second, onAccent                                 = "second", "onAccent"
	right, center                                    = "right", "center"

	narrowBelow                       = 700.0
	headingsHigh, pathHigh            = 46.0, 34.0
	everyOne, wholeLine               = "every one", "the whole line"
	nameSize, textSize, smallTextSize = 13.0, 12.0, 11.0
	tinyTextSize                      = 10.5
)

type at = runstatus.Point

type line struct {
	runstatus.FollowedLine
	name    string
	touches []string
	above   int
}

type drawing struct {
	*Model
	runstatus.Followed
	width, height float64
	narrow        bool
	more          float64
	stays         bool
	lines         []*line
}

func Draw(m *Model, asked runstatus.FollowedAsked) *runstatus.Followed {
	one := m.automation(asked.Graph)
	if one == nil {
		asked.Graph = ""
	}
	d := &drawing{Model: m, width: float64(asked.Width), narrow: float64(asked.Width) < narrowBelow}
	d.more = max(0, min(500, d.width-741))
	d.Asked, d.Marks, d.Changes.Each, d.Pace = asked, []runstatus.FollowedMark{}, []runstatus.FollowedChange{}, pace
	if !d.narrow {
		d.Page.Headings = headingsHigh
	}
	d.Page.As = "path"
	if d.Graphs = []runstatus.FollowedGraph{}; one != nil {
		d.Page.Legend = runstatus.Frame{Width: d.width, Height: pathHigh}
		d.Graphs = []runstatus.FollowedGraph{
			{GraphKind: runstatus.GraphKind{Title: "All automations", Icon: edge.IconBolt}},
			{GraphKind: runstatus.GraphKind{Title: one.Name, Icon: one.Icon}, Word: one.Name, Here: true, Press: runstatus.FollowedAsked{Graph: one.Name}}}
	}
	high := float64(asked.Height) - d.Page.Legend.Height
	d.Page.Drawing = runstatus.Frame{Y: d.Page.Legend.Height, Width: d.width, Height: high}
	d.Page.Changes.Y = float64(asked.Height)
	if d.height = high - d.Page.Headings; one != nil {
		d.oneAutomation(one)
	} else {
		d.everyAutomation()
	}
	d.joins()
	d.arrivals()
	tenths.All(&d.Followed)
	return &d.Followed
}

func (d *drawing) isOpen(what string) bool { return slices.Contains(d.Asked.Open, what) }

func (d *drawing) opens(what string) *runstatus.FollowedAsked {
	return &runstatus.FollowedAsked{Graph: d.Asked.Graph, Open: append(slices.Clone(d.Asked.Open), what)}
}

func (d *drawing) closes(what string) *runstatus.FollowedAsked {
	return &runstatus.FollowedAsked{Graph: d.Asked.Graph, Open: slices.DeleteFunc(slices.Clone(d.Asked.Open), func(is string) bool { return is == what })}
}

func (d *drawing) goesTo(automation string) *runstatus.FollowedAsked {
	if d.automation(automation) == nil || automation == d.Asked.Graph {
		return nil
	}
	return &runstatus.FollowedAsked{Graph: automation}
}

func (d *drawing) box(x, y, width, height, radius float64, m runstatus.FollowedMark) {
	m.Kind, m.Stays = cmp.Or(m.Kind, "box"), d.stays
	m.X, m.Y, m.Width, m.Height, m.Radius = x+width/2, y+height/2, width, height, &radius
	d.Marks = append(d.Marks, m)
}

func (d *drawing) disc(x, y, radius float64, m runstatus.FollowedMark) {
	d.box(x-radius, y-radius, 2*radius, 2*radius, radius, m)
}

func (d *drawing) health(x, y, radius float64, is runstatus.Health, m runstatus.FollowedMark) {
	m.Kind, m.Health = "status", cmp.Or(is, runstatus.HealthNone)
	d.disc(x, y, radius, m)
}

func (d *drawing) icon(name string, x, y, size float64, tone, of string) {
	d.Icons = append(d.Icons, runstatus.FollowedIcon{Name: name, X: x, Y: y, Size: size, Tone: tone, Of: of, Stays: d.stays})
}

func (d *drawing) write(x, y float64, t runstatus.FollowedText) {
	if t.Text != "" {
		t.X, t.Y, t.Size, t.Stays = x, y, cmp.Or(t.Size, textSize), d.stays
		d.Texts = append(d.Texts, t)
	}
}

func (d *drawing) heading(x float64, title, says string) {
	if !d.narrow {
		d.Headings = append(d.Headings, runstatus.FollowedHeading{Title: title, Says: says, X: x})
	}
}

type stroke struct {
	runstatus.FollowedLine
	above int
}

func plainStroke(width float64, faint bool) stroke {
	return stroke{FollowedLine: runstatus.FollowedLine{Width: width, Faint: faint}}
}

func (d *drawing) strokeOf(s *Stream, j *Job, idle stroke) stroke {
	switch {
	case s != nil && s.fails():
		return stroke{runstatus.FollowedLine{Width: 1.6, Health: runstatus.HealthError}, 1}
	case j == nil:
		return idle
	case j.Stands == engine.Running || j.Stands == engine.Starting:
		return stroke{runstatus.FollowedLine{Width: 2, Tone: accent}, 3}
	}
	return stroke{runstatus.FollowedLine{Width: 1.4, Tone: accent, Faint: true}, 2}
}

func (d *drawing) line(name, from, to string, points []runstatus.FollowedPoint, as stroke, touches ...string) {
	is := &line{as.FollowedLine, name, touches, as.above}
	is.From, is.To, is.Points = from, to, points
	d.lines = append(d.lines, is)
}

func staying(points []runstatus.FollowedPoint, which ...int) []runstatus.FollowedPoint {
	for _, i := range which {
		points[i].Stays = true
	}
	return points
}

func curve(fromX, fromY, toX, toY float64) []runstatus.FollowedPoint {
	return routes.Curve(at{X: fromX, Y: fromY}, at{X: toX, Y: toY})
}

func (d *drawing) joins() {
	slices.SortStableFunc(d.lines, func(a, b *line) int { return cmp.Compare(a.above, b.above) })
	d.Lines = []runstatus.FollowedLine{}
	touching := map[string][]int{}
	for i, l := range d.lines {
		d.Lines = append(d.Lines, l.FollowedLine)
		for _, key := range l.touches {
			touching[key] = append(touching[key], i)
		}
	}
	for i := range d.Rows {
		d.Rows[i].Joined = touching[d.Rows[i].Key]
	}
	for i := range d.Marks {
		if m := &d.Marks[i]; m.Label != "" {
			m.Joined = touching[m.Key]
		}
	}
}

func (d *drawing) lineNamed(name string) int {
	return slices.IndexFunc(d.lines, func(l *line) bool { return l.name == name })
}

func keysOf(jobs []*Job) (keys []string) {
	for _, j := range jobs {
		keys = append(keys, jobKey(j))
	}
	return keys
}

func jobKey(j *Job) string { return "job " + j.Key }

func count(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}
