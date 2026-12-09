package ui

import (
	"reflect"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
)

// Routines is the Routines window's content: every routine (`routines
// list`) with its health, schedule in words, last run and summary from run
// status; a routine opens its window. The list is read again when what
// the routines are changes in run status (a run ending, a routine paused or
// deleted). It mirrors autonomator-ui's RoutinesModel and RoutinesListView.
type Routines struct {
	cli   cli.CLI
	async Async
	// openRoutine opens a routine's screen.
	openRoutine func(name string)
	turnOn      func(name string)
	turning     *listTurnOn
	now         func() time.Time

	routines   []cli.RoutineInfo
	status     *cli.RunStatus
	loadError  string
	loaded     bool
	generation int

	scroll *container.Scroll
}

// NewRoutines makes the Routines window's content; Load reads it, Update
// gives it run status.
// turnOn opens a routine's window on its Turn On review (one with
// something to trust).
func NewRoutines(c cli.CLI, async Async, openRoutine, turnOn func(string)) *Routines {
	r := &Routines{cli: c, async: async, openRoutine: openRoutine, turnOn: turnOn, now: time.Now}
	r.turning = &listTurnOn{async: async, redraw: r.refresh, turnedOn: r.Load}
	r.scroll = container.NewVScroll(container.NewVBox())
	r.refresh()
	return r
}

// Content is what the window shows.
func (r *Routines) Content() fyne.CanvasObject { return r.scroll }

// Load reads the routines; only the latest answer counts.
func (r *Routines) Load() {
	r.generation++
	mine := r.generation
	r.async(func() func() {
		list, err := r.cli.Routines()
		return func() {
			if mine != r.generation {
				return
			}
			if err != nil {
				r.loadError = err.Error()
			} else {
				r.routines, r.loadError = list, ""
			}
			r.loaded = true
			r.turning.loaded()
			r.refresh()
		}
	})
}

// Update shows a new run status, and reads the list again when what the
// routines are changed (their names, last outcomes, whether they're on).
func (r *Routines) Update(s *cli.RunStatus) {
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

func routinesShape(s *cli.RunStatus) [][3]string {
	if s == nil {
		return nil
	}
	var out [][3]string
	for _, rt := range s.Routines {
		outcome := ""
		if rt.LastRun != nil {
			outcome = rt.LastRun.Outcome
		}
		on := "off"
		if rt.Enabled {
			on = "on"
		}
		out = append(out, [3]string{rt.Name, outcome, on})
	}
	return out
}

// shownChanged is whether a new run status changes what a screen shows:
// anything but its heartbeat, or whether the core responds. A screen
// isn't drawn again otherwise, so a click isn't lost to its buttons being
// made anew between press and release.
func shownChanged(was, is *cli.RunStatus, now time.Time) bool {
	if was == nil || is == nil || responding(was, now) != responding(is, now) {
		return was != is
	}
	a, b := *was, *is
	a.ValidUntil, b.ValidUntil = nil, nil
	return !reflect.DeepEqual(a, b)
}

// responding is whether the core's status is readable and not past its
// validUntil: the frontends' one judgement.
func responding(s *cli.RunStatus, now time.Time) bool {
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
		origin := func(rt cli.RoutineInfo) (string, string) { return rt.Remote, rt.RemoteState }
		for _, o := range grouped(r.routines, origin, r.status, r.now(), "No routines installed.", r.row, listDivider) {
			box.Add(o)
		}
	}
	return box
}

func (r *Routines) header() fyne.CanvasObject {
	title := lines(pageTitle("Routines"))
	if r.status != nil && r.status.Summary != "" && responding(r.status, r.now()) {
		title.Add(secondary(r.status.Summary))
	}
	return title
}

// row is one routine: its health and name, its schedule, its last run, its
// summary; the whole row opens it, and a right-click copies its summary and
// reason.
func (r *Routines) row(rt cli.RoutineInfo) fyne.CanvasObject {
	st := r.status.Routine(rt.Name)
	health, summary, running := standing(st, rt.Health, rt.Summary, rt.Running)
	last := rt.LastRun
	if st != nil {
		if st.LastRun != nil {
			last = st.LastRun
		}
	}
	name := container.NewHBox(rowTitle(rt.Name))
	schedule := rt.ScheduleText
	if schedule == "" {
		schedule = "No schedule"
	}
	body := lines(name, secondary(schedule))
	reason := ""
	if last != nil {
		body.Add(lastRunLine(last, r.now()))
		reason = last.Reason
	}
	name2 := rt.Name
	on := r.turning.button(name2, rt.Can("turn-on"), rt.Trusted, func() { r.turnOn(name2) }, func() error { return r.cli.TurnOn(name2) })
	return listRow(health, running, padded(4, 4, 0, 0, body), summary, reason, on, func() { r.openRoutine(name2) })
}

// listTurnOn is a list's Turn On: a row with something to trust opens its
// window on its review (Turn On…); a trusted one is only resumed, at once
// (Turn On), Turning On… until the list is read again, and why it couldn't
// shows above the list.
type listTurnOn struct {
	async  Async
	redraw func()
	// turnedOn reads the list again once one is on; working is the one
	// being turned on, and turned whether the command is done.
	turnedOn func()
	working  string
	turned   bool
	err      string
}

// button is a row's Turn On while it needs turning on (nil when it doesn't):
// review opens its review; work turns it on.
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

// errors are why the last turn-on failed, for above the list.
func (l *listTurnOn) errors() []fyne.CanvasObject {
	if l.err == "" {
		return nil
	}
	return []fyne.CanvasObject{errorRow(l.err)}
}

// rowTitle is a list row's name: bold, a little bigger than the lines under it.
func rowTitle(s string) *widget.Label {
	l := widget.NewLabelWithStyle(s, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	l.SizeName = theme.SizeNameSubHeadingText
	return l
}

// lastRunLine is a last run in a line: when, how it ended, why.
func lastRunLine(last *cli.LastRun, now time.Time) fyne.CanvasObject {
	at := "Waiting for its turn"
	if last.StartedAt != nil {
		at = "Last run " + when(*last.StartedAt, now)
	}
	row := container.NewHBox(secondaryLine(at), outcomeTag(last.Outcome))
	if last.Reason != "" {
		reason := secondary(last.Reason)
		reason.Wrapping, reason.Truncation = fyne.TextWrapOff, fyne.TextTruncateEllipsis
		return container.NewBorder(nil, nil, row, nil, reason)
	}
	return container.NewHBox(row, layout.NewSpacer())
}
