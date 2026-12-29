package followedlayout

import (
	"cmp"
	"reflect"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/lettering"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/tenths"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func Draw(m *Model, asked runstatus.FollowedAsked) *runstatus.Followed {
	d, page := m.indexed(), pageOf(float64(asked.Width), float64(asked.Height))
	l := &layout{drawn: d, word: asked.Graph, width: page.Drawing.Width, tall: page.Drawing.Width < tallBelow, shown: d.toShow(asked),
		opened: openings{graph: asked.Graph, each: asked.Open, change: asked.Change},
		named:  map[string]*mark{}, holds: map[*Evaluator]*mark{}, pieceAt: map[string]*mark{}, between: map[[2]string]*line{}, rowNames: map[string]string{}, ends: map[string]string{}}
	switch page.Headings = headingsHigh; {
	case l.tall && l.isSmall():
		page.Headings = noHeadings
	case l.tall:
		page.Headings = tallHeadingsHigh
	}
	l.height = page.Drawing.Height - page.Headings
	if l.shown != nil {
		l.opened.change = l.shown.Key
	}
	switch asked.Graph {
	case "":
		l.everything()
	case engine.EndStatus:
		l.status()
	case engine.EndAutomations:
		l.list(asked.Graph, graphOf(asked.Graph).title, string(Automations), l.Seen.Automations)
	case engine.EndStreams:
		l.list(asked.Graph, graphOf(asked.Graph).title, "streams", l.Seen.Streams)
	case engine.EndProviders:
		l.list(asked.Graph, graphOf(asked.Graph).title, "providers", l.Seen.Providers)
	default:
		l.small(graphOf(asked.Graph))
	}
	l.finished()
	drawing := &runstatus.Followed{Asked: asked, Page: page, Title: "What's followed", Graphs: l.legend(), Width: l.drawnWide, Height: l.drawnTo, Stays: l.stays, Reveal: l.reveal,
		Headings: l.apart(), Frames: l.frames, Rows: l.rows, Joints: l.joints, Icons: l.icons, Texts: l.texts, Shown: l.shownAs(l.shown), Quiet: l.shownAs(d.lately()), Changes: l.latest(), Pace: pace}
	for _, is := range l.lines {
		drawing.Lines = append(drawing.Lines, is.FollowedLine)
	}
	for _, is := range l.marks {
		drawing.Marks = append(drawing.Marks, is.FollowedMark)
	}
	inTenths(reflect.ValueOf(drawing).Elem())
	return drawing
}

func (l *layout) isSmall() bool {
	return !slices.Contains([]string{"", engine.EndStatus, engine.EndAutomations, engine.EndStreams, engine.EndProviders}, l.word)
}

func (l *layout) finished() {
	for _, is := range l.lines {
		is.length = lengthOf(is.Points)
		if !is.after {
			for _, e := range is.brings {
				if carriesHealth(e) && isBad(e.Health) {
					is.Health = worse(is.Health, e.Health)
				}
			}
		}
		switch {
		case is.Width != 0 && is.Health != "":
			is.Width = max(1.8, is.Width*.8)
		case is.Width != 0:
		case is.Health != "":
			is.Width = 1.6
		case is.Faint:
			is.Width = .8
		default:
			is.Width = 1.1
		}
	}
	for _, m := range l.marks {
		if m.Kind == status || m.Kind == app {
			m.Health = cmp.Or(m.Health, runstatus.HealthNone)
		}
	}
	l.saysWhenPointedAt()
	l.stoodFor()
}

func (l *layout) apart() []runstatus.FollowedHeading {
	var shown []runstatus.FollowedHeading
	edge := -9.0
	for i, h := range l.headings {
		wide := lettering.Width(h.Title, textSize) * lettering.Bold
		if h.X-wide/2 < edge+8 {
			continue
		}
		says, room := lettering.Width(h.Says, smallTextSize), 999.0
		if i+1 < len(l.headings) {
			room = l.headings[i+1].X - h.X
		}
		if l.tall || h.X-says/2 < edge+8 || says/2+40 > room {
			h.Says, says = "", 0
		}
		edge = h.X + max(wide, says)/2
		shown = append(shown, h)
	}
	return shown
}

func inTenths(v reflect.Value) {
	switch v.Kind() {
	case reflect.Float64:
		v.SetFloat(tenths.Of(v.Float()))
	case reflect.Struct:
		for i := range v.NumField() {
			inTenths(v.Field(i))
		}
	case reflect.Slice:
		for i := range v.Len() {
			inTenths(v.Index(i))
		}
	case reflect.Pointer:
		if !v.IsNil() {
			inTenths(v.Elem())
		}
	}
}
