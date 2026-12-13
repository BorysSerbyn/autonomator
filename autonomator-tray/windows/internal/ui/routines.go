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

const (
	RoutinesSection = "routines"
	HooksSection    = "hooks"
)

type Routines struct {
	cli         cli.CLI
	win         fyne.Window
	async       Async
	section     string
	openRoutine func(name string)
	review      func(name string)
	openStream  func(name string)
	turning     map[string]*turnOn
	now         func() time.Time

	words        map[string]contract.Section
	routines     []contract.HookView
	streams      []contract.StreamView
	status       *contract.RunStatus
	loadError    string
	streamsError string
	loaded       bool
	generation   int

	scroll *container.Scroll
}

func NewRoutines(c cli.CLI, win fyne.Window, async Async, section string, openRoutine, review, openStream func(string)) *Routines {
	r := &Routines{cli: c, win: win, async: async, section: section, openRoutine: openRoutine, review: review, openStream: openStream,
		now: time.Now, turning: map[string]*turnOn{}}
	r.scroll = container.NewVScroll(container.NewVBox())
	r.refresh()
	return r
}

func (r *Routines) Content() fyne.CanvasObject { return r.scroll }

func (r *Routines) Load() {
	r.generation++
	mine := r.generation
	r.async(func() func() {
		var paths contract.PathsOutput
		if r.words == nil {
			paths, _ = r.cli.Paths()
		}
		list, err := r.list()
		var streams []contract.StreamView
		var serr error
		if r.hooks() {
			streams, serr = r.cli.Streams()
		}
		return func() {
			if mine != r.generation {
				return
			}
			if r.words == nil && len(paths.Sections) > 0 {
				r.words = map[string]contract.Section{}
				for _, w := range paths.Sections {
					r.words[w.Name] = w
				}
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

func (r *Routines) hooks() bool { return r.section == HooksSection }

func (r *Routines) list() ([]contract.HookView, error) {
	if r.hooks() {
		return r.cli.Hooks()
	}
	return r.cli.Routines()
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
	words := r.words[r.section]
	box := container.NewVBox(r.header(words))
	if !tray.Responding(r.status, r.now()) {
		box.Add(banner(words.StaleTitle, words.StaleText))
	}
	switch {
	case r.loadError != "":
		box.Add(banner("Couldn't read the "+strings.ToLower(words.Title), r.loadError))
	case !r.loaded:
		box.Add(spinner())
	default:
		origin := func(rt contract.HookView) (string, string) { return rt.Remote, rt.RemoteState }
		for _, o := range grouped(r.routines, origin, r.status, r.now(), words.Empty, r.row, listDivider) {
			box.Add(o)
		}
	}
	if !r.hooks() {
		return box
	}
	streams := r.words["streams"]
	box.Add(padded(8, 0, 0, 0, heading(streams.Title, false)))
	switch {
	case r.streamsError != "":
		box.Add(banner("Couldn't read the "+strings.ToLower(streams.Title), r.streamsError))
	case r.loaded:
		origin := func(w contract.StreamView) (string, string) { return w.Remote, w.RemoteState }
		for _, o := range grouped(r.streams, origin, r.status, r.now(), streams.Empty, r.streamRow, divider) {
			box.Add(o)
		}
	}
	if words.Footer != "" {
		box.Add(rich(words.Footer))
	}
	return box
}

func (r *Routines) header(words contract.Section) fyne.CanvasObject {
	title := lines(pageTitle(words.Title))
	if words.Subtitle != "" {
		title.Add(secondary(words.Subtitle))
	}
	if !r.hooks() && r.status != nil && r.status.Summary != "" && tray.Responding(r.status, r.now()) {
		title.Add(secondary(r.status.Summary))
	}
	return title
}

func (r *Routines) row(rt contract.HookView) fyne.CanvasObject {
	name := container.NewHBox(rowTitle(rt.Name))
	if r.hooks() {
		name.Add(tag(capitalized(rt.Called), ""))
	}
	body := lines(name, secondary(rt.ListText))
	reason := ""
	if last := rt.LastRun; last != nil {
		body.Add(lastRunLine(last, r.now()))
		reason = last.Reason
	}
	n := rt.Name
	return listRow(rt.Health, rt.Running, padded(4, 4, 0, 0, body), rt.Summary, reason, r.turnOn(rt).button(),
		func() { r.openRoutine(n) })
}

func (r *Routines) turnOn(rt contract.HookView) *turnOn {
	key := rt.Remote + "/" + rt.Name
	if t, ok := r.turning[key]; ok {
		return t
	}
	view := func() contract.HookView {
		for _, v := range r.routines {
			if v.Remote+"/"+v.Name == key {
				return v
			}
		}
		return contract.HookView{}
	}
	actions := func() []contract.Action { return view().Actions }
	standing := func() (bool, []contract.DependencyRow) { v := view(); return v.Trusted, v.Dependencies }
	t := newTurnOn(r.cli, r.async, r.win, rt.Name, newPendingAction(r.async, r.refresh), actions, standing,
		reviewOf(r.cli, actions, routineReviewed), r.Load)
	name := rt.Name
	t.elsewhere = func() { r.review(name) }
	r.turning[key] = t
	return t
}

func (r *Routines) streamRow(w contract.StreamView) fyne.CanvasObject {
	name := container.NewHBox(rowTitle(w.Name), tag(w.Summary, healthColours[w.Health]))
	heard := "No hook listens"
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
