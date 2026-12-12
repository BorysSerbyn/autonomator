package ui

import (
	"reflect"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type Routines struct {
	cli         cli.CLI
	async       Async
	openRoutine func(name string)
	turnOn      func(name string)
	openStream  func(name string)
	turning     *listTurnOn
	now         func() time.Time

	routines     []contract.HookView
	streams      []contract.StreamView
	status       *contract.RunStatus
	loadError    string
	streamsError string
	loaded       bool
	generation   int

	scroll *container.Scroll
}

func NewRoutines(c cli.CLI, async Async, openRoutine, turnOn, openStream func(string)) *Routines {
	r := &Routines{cli: c, async: async, openRoutine: openRoutine, turnOn: turnOn, openStream: openStream, now: time.Now}
	r.turning = &listTurnOn{async: async, redraw: r.refresh, turnedOn: r.Load}
	r.scroll = container.NewVScroll(container.NewVBox())
	r.refresh()
	return r
}

func (r *Routines) Content() fyne.CanvasObject { return r.scroll }

func (r *Routines) Load() {
	r.generation++
	mine := r.generation
	r.async(func() func() {
		list, err := r.cli.Routines()
		streams, serr := r.cli.Streams()
		return func() {
			if mine != r.generation {
				return
			}
			r.loadError, r.streamsError = "", ""
			if err != nil {
				r.loadError = err.Error()
			} else {
				r.routines = list
			}
			if serr != nil {
				r.streamsError = serr.Error()
			} else {
				r.streams = streams
			}
			r.loaded = true
			r.turning.loaded()
			r.refresh()
		}
	})
}

func (r *Routines) Update(s *contract.RunStatus) {
	changed := !reflect.DeepEqual(routinesShape(r.status), routinesShape(s)) || rowsChanged(r.status, s)
	shown := shownChanged(r.status, s, r.now())
	r.status = s
	if shown {
		r.refresh()
	}
	if changed {
		r.Load()
	}
}

func routinesShape(s *contract.RunStatus) [][4]string {
	if s == nil {
		return nil
	}
	var out [][4]string
	for _, rt := range s.Routines {
		outcome := ""
		if rt.LastRun != nil {
			outcome = rt.LastRun.Outcome
		}
		on := "off"
		if rt.Enabled {
			on = "on"
		}
		out = append(out, [4]string{rt.Name, outcome, on, rt.Problem})
	}
	return out
}

func shownChanged(was, is *contract.RunStatus, now time.Time) bool {
	if was == nil || is == nil || responding(was, now) != responding(is, now) {
		return was != is
	}
	a, b := *was, *is
	a.ValidUntil, b.ValidUntil = nil, nil
	return !reflect.DeepEqual(a, b)
}

func responding(s *contract.RunStatus, now time.Time) bool {
	return s != nil && s.ValidUntil != nil && !now.After(*s.ValidUntil)
}

func (r *Routines) refresh() {
	setContent(r.scroll, padded(16, 16, 16, 16, r.render()))
}

func (r *Routines) render() fyne.CanvasObject {
	box := container.NewVBox(r.header())
	box.Objects = append(box.Objects, r.turning.errors()...)
	if !responding(r.status, r.now()) {
		box.Add(banner("Not responding", "The scheduler isn't updating its status, so what's shown may be out of date."))
	}
	switch {
	case r.loadError != "":
		box.Add(banner("Couldn't read the routines", r.loadError))
	case !r.loaded:
		box.Add(spinner())
	default:
		origin := func(rt contract.HookView) (string, string) { return rt.Remote, rt.RemoteState }
		for _, o := range grouped(r.routines, origin, r.status, r.now(), "No routines installed.", r.row, listDivider) {
			box.Add(o)
		}
	}
	box.Add(padded(8, 0, 0, 0, heading("Streams", false)))
	switch {
	case r.streamsError != "":
		box.Add(banner("Couldn't read the streams", r.streamsError))
	case r.loaded:
		origin := func(w contract.StreamView) (string, string) { return w.Remote, w.RemoteState }
		for _, o := range grouped(r.streams, origin, r.status, r.now(), "No streams.", r.streamRow, divider) {
			box.Add(o)
		}
	}
	box.Add(rich("Add a hook or a stream from a terminal: `" + r.cli.Command + " guide hooks` says how."))
	return box
}

func (r *Routines) header() fyne.CanvasObject {
	title := lines(pageTitle("Routines"))
	if r.status != nil && r.status.Summary != "" && responding(r.status, r.now()) {
		title.Add(secondary(r.status.Summary))
	}
	return title
}

func (r *Routines) row(rt contract.HookView) fyne.CanvasObject {
	st := cli.RoutineEntry(r.status, rt.Name)
	health, summary, running := standing(st, rt.Health, rt.Summary, rt.Running)
	last := rt.LastRun
	if st != nil {
		if st.LastRun != nil {
			last = st.LastRun
		}
	}
	kind := "Prompt"
	if rt.Program != nil {
		kind = "Program"
	}
	body := lines(container.NewHBox(rowTitle(rt.Name), tag(kind, "")), secondary(triggerText(rt)))
	reason := ""
	if last != nil {
		body.Add(lastRunLine(last, r.now()))
		reason = last.Reason
	}
	name, actions := rt.Name, rt.Actions
	on := r.turning.button(name, cli.Can(actions, "turn-on"), rt.Trusted, func() { r.turnOn(name) },
		func() error { return r.cli.Act(nil, actions, "turn-on") })
	return listRow(health, running, padded(4, 4, 0, 0, body), summary, reason, on, func() { r.openRoutine(name) })
}

func triggerText(rt contract.HookView) string {
	switch {
	case rt.On != nil:
		return onText(*rt.On)
	case rt.ScheduleText != "":
		return rt.ScheduleText
	}
	return "No schedule"
}

func (r *Routines) streamRow(w contract.StreamView) fyne.CanvasObject {
	name := container.NewHBox(rowTitle(w.Name))
	for _, t := range streamTags(w) {
		name.Add(t)
	}
	heard := "No hook listens"
	if len(w.Hooks) > 0 {
		heard = "Heard by " + strings.Join(w.Hooks, ", ")
	}
	body := lines(name, secondary(modeText(w)), secondary(heard))
	if w.Error != "" {
		why := w.Error
		if w.ErrorAt != nil {
			why += " (since " + when(*w.ErrorAt, r.now()) + ")"
		}
		l := text(why)
		l.Importance = widget.DangerImportance
		body.Add(l)
	}
	n := w.Name
	row := newLinkRow(func() { r.openStream(n) }, padded(4, 4, 0, 0, body))
	row.copies = []copyItem{{"Copy Error", w.Error}}
	return row
}

type listTurnOn struct {
	async    Async
	redraw   func()
	turnedOn func()
	working  string
	turned   bool
	err      string
}

func (l *listTurnOn) button(name string, needed, trusted bool, review func(), work func() error) *widget.Button {
	if !needed {
		return nil
	}
	b := widget.NewButton("Turn On…", review)
	if trusted {
		b = widget.NewButton("Turn On", func() { l.turnOn(name, work) })
	}
	if l.working == name {
		b.SetText("Turning On…")
		b.Disable()
	}
	b.Importance = widget.HighImportance
	return b
}

func (l *listTurnOn) turnOn(name string, work func() error) {
	l.working, l.turned, l.err = name, false, ""
	l.redraw()
	l.async(func() func() {
		err := work()
		return func() {
			l.turned = true
			if err != nil {
				l.err = "Couldn't turn on " + name + ": " + err.Error()
				l.loaded()
			}
			l.turnedOn()
			l.redraw()
		}
	})
}

func (l *listTurnOn) loaded() {
	if l.turned {
		l.working, l.turned = "", false
	}
}

func (l *listTurnOn) errors() []fyne.CanvasObject {
	if l.err == "" {
		return nil
	}
	return []fyne.CanvasObject{errorRow(l.err)}
}

func rowTitle(s string) *widget.Label {
	l := widget.NewLabelWithStyle(s, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	l.SizeName = theme.SizeNameSubHeadingText
	return l
}

func lastRunLine(last *contract.RunStatusRun, now time.Time) fyne.CanvasObject {
	at := "Waiting for its turn"
	if !last.StartedAt.IsZero() {
		at = "Last run " + when(last.StartedAt, now)
	}
	row := container.NewHBox(secondaryLine(at), outcomeTag(last.Outcome))
	if last.Reason != "" {
		reason := secondary(last.Reason)
		reason.Wrapping, reason.Truncation = fyne.TextWrapOff, fyne.TextTruncateEllipsis
		return container.NewBorder(nil, nil, row, nil, reason)
	}
	return container.NewHBox(row, layout.NewSpacer())
}
