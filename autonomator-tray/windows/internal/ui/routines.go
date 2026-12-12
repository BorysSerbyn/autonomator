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
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

type Routines struct {
	cli         cli.CLI
	win         fyne.Window
	async       Async
	openRoutine func(name string)
	openStream  func(name string)
	turning     map[string]*turnOn
	now         func() time.Time

	routines     []contract.RoutineView
	streams      []contract.StreamView
	status       *contract.RunStatus
	loadError    string
	streamsError string
	loaded       bool
	generation   int

	scroll *container.Scroll
}

func NewRoutines(c cli.CLI, win fyne.Window, async Async, openRoutine, openStream func(string)) *Routines {
	r := &Routines{cli: c, win: win, async: async, openRoutine: openRoutine, openStream: openStream, now: time.Now,
		turning: map[string]*turnOn{}}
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
			for _, t := range r.turning {
				t.pending.settle()
			}
			r.refresh()
		}
	})
}

func (r *Routines) Update(s *contract.RunStatus) {
	changed := !reflect.DeepEqual(entries(r.status), entries(s)) || rowsChanged(r.status, s)
	shown := shownChanged(r.status, s, r.now())
	r.status = s
	if shown {
		r.refresh()
	}
	if changed {
		r.Load()
	}
}

func (r *Routines) refresh() {
	setContent(r.scroll, padded(16, 16, 16, 16, r.render()))
}

func (r *Routines) render() fyne.CanvasObject {
	box := container.NewVBox(r.header())
	if !tray.Responding(r.status, r.now()) {
		box.Add(banner("Not responding", "The scheduler isn't updating its status, so what's shown may be out of date."))
	}
	switch {
	case r.loadError != "":
		box.Add(banner("Couldn't read the routines", r.loadError))
	case !r.loaded:
		box.Add(spinner())
	default:
		origin := func(rt contract.RoutineView) (string, string) { return rt.Remote, rt.RemoteState }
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
	box.Add(rich("Add a routine or a stream from a terminal: `" + r.cli.Command + " guide routines` says how."))
	return box
}

func (r *Routines) header() fyne.CanvasObject {
	title := lines(pageTitle("Routines"))
	if r.status != nil && r.status.Summary != "" && tray.Responding(r.status, r.now()) {
		title.Add(secondary(r.status.Summary))
	}
	return title
}

func (r *Routines) row(rt contract.RoutineView) fyne.CanvasObject {
	body := lines(container.NewHBox(rowTitle(rt.Name), tag(rt.Called, "")), secondary(rt.When))
	reason := ""
	if last := rt.LastRun; last != nil {
		body.Add(lastRunLine(last, r.now()))
		reason = last.Reason
	}
	name := rt.Name
	return listRow(rt.Health, rt.Running, padded(4, 4, 0, 0, body), rt.Summary, reason, r.turnOn(rt).button(),
		func() { r.openRoutine(name) })
}

func (r *Routines) turnOn(rt contract.RoutineView) *turnOn {
	key := rt.Remote + "/" + rt.Name
	if t, ok := r.turning[key]; ok {
		return t
	}
	actions := func() []contract.Action {
		for _, v := range r.routines {
			if v.Remote+"/"+v.Name == key {
				return v.Actions
			}
		}
		return nil
	}
	t := newTurnOn(r.cli, r.async, r.win, rt.Name, newPendingAction(r.async, r.refresh), actions,
		reviewOf(r.cli, actions, routineReviewed), r.Load)
	r.turning[key] = t
	return t
}

func (r *Routines) streamRow(w contract.StreamView) fyne.CanvasObject {
	name := container.NewHBox(rowTitle(w.Name), tag(w.Summary, healthColours[w.Health]))
	heard := "No routine listens"
	if len(w.Dependents) > 0 {
		var names []string
		for _, d := range w.Dependents {
			names = append(names, d.Name)
		}
		heard = "Heard by " + strings.Join(names, ", ")
	}
	body := lines(name, secondary(w.ModeText), secondary(heard))
	n := w.Name
	row := newLinkRow(func() { r.openStream(n) }, padded(4, 4, 0, 0, body))
	row.copies = []copyItem{{"Copy Status", w.Summary}}
	return row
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
	row := container.NewHBox(secondaryLine(at), outcomeTag(last.Outcome, last.Health))
	if last.Reason != "" {
		reason := secondary(last.Reason)
		reason.Wrapping, reason.Truncation = fyne.TextWrapOff, fyne.TextTruncateEllipsis
		return container.NewBorder(nil, nil, row, nil, reason)
	}
	return container.NewHBox(row, layout.NewSpacer())
}
