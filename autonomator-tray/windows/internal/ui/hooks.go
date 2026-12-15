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
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

type Hooks struct {
	cli        cli.CLI
	win        fyne.Window
	async      Async
	openHook   func(name string)
	review     func(name string)
	openStream func(name string)
	turning    map[string]*turnOn
	now        func() time.Time

	words        map[string]contract.Section
	hooks        []contract.HookView
	streams      []contract.StreamView
	status       *contract.RunStatus
	loadError    string
	streamsError string
	loaded       bool
	generation   int

	scroll *container.Scroll
}

func NewHooks(c cli.CLI, win fyne.Window, async Async, openHook, review, openStream func(string)) *Hooks {
	r := &Hooks{cli: c, win: win, async: async, openHook: openHook, review: review, openStream: openStream,
		now: time.Now, turning: map[string]*turnOn{}}
	r.scroll = container.NewVScroll(container.NewVBox())
	r.refresh()
	return r
}

func (r *Hooks) Content() fyne.CanvasObject { return r.scroll }

func (r *Hooks) Load() { r.reload(nil) }

func (r *Hooks) reload(then func()) {
	r.generation++
	mine := r.generation
	r.async(func() func() {
		var paths contract.PathsOutput
		if r.words == nil {
			paths, _ = r.cli.Paths()
		}
		list, err := r.cli.AutomationsList(cli.AutomationsListFlags{})
		streams, serr := r.cli.StreamsList(cli.StreamsListFlags{})
		return func() {
			if mine != r.generation {
				if then != nil {
					then()
				}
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
				r.hooks = list
			}
			if serr != nil {
				r.streamsError = serr.Error()
			} else {
				r.streams = streams
			}
			r.loaded = true
			r.refresh()
			if then != nil {
				then()
			}
		}
	})
}

func (r *Hooks) Update(s *contract.RunStatus) {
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

func (r *Hooks) refresh() {
	setContent(r.scroll, padded(16, 16, 16, 16, r.render()))
}

func (r *Hooks) render() fyne.CanvasObject {
	words := r.words["automations"]
	box := container.NewVBox(r.header(words))
	if !tray.Responding(r.status, r.now()) {
		box.Add(banner(words.StaleTitle, words.StaleText))
	}
	switch {
	case r.loadError != "":
		box.Add(banner(words.ErrorTitle, r.loadError))
	case !r.loaded:
		box.Add(spinner())
	default:
		origin := func(rt contract.HookView) (string, string) { return rt.Remote, rt.RemoteState }
		for _, o := range grouped(r.hooks, origin, r.status, r.now(), words.Empty, r.row, listDivider) {
			box.Add(o)
		}
	}
	streams := r.words["streams"]
	box.Add(padded(8, 0, 0, 0, heading(streams.Title, false)))
	switch {
	case r.streamsError != "":
		box.Add(banner(streams.ErrorTitle, r.streamsError))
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

func (r *Hooks) header(words contract.Section) fyne.CanvasObject {
	title := lines(pageTitle(words.Title))
	if words.Subtitle != "" {
		title.Add(secondary(words.Subtitle))
	}
	if r.status != nil && r.status.Summary != "" && tray.Responding(r.status, r.now()) {
		title.Add(secondary(r.status.Summary))
	}
	return title
}

func (r *Hooks) row(rt contract.HookView) fyne.CanvasObject {
	name := container.NewHBox(rowTitle(rt.Name))
	if rt.Tag != "" {
		name.Add(tag(rt.Tag, ""))
	}
	rest := []fyne.CanvasObject{secondary(rt.ListText)}
	reason := ""
	if last := rt.LastRun; last != nil {
		rest = append(rest, lastRunLine(last, r.now()))
		reason = last.Reason
	}
	n := rt.Name
	return listRow(rt.Health, rt.Running, hookIcon(rt.Icon), name, rest, rt.Summary, reason, r.turnOn(rt).button(),
		func() { r.openHook(n) })
}

func (r *Hooks) turnOn(rt contract.HookView) *turnOn {
	key := rt.Remote + "/" + rt.Name
	if t, ok := r.turning[key]; ok {
		return t
	}
	view := func() contract.HookView {
		for _, v := range r.hooks {
			if v.Remote+"/"+v.Name == key {
				return v
			}
		}
		return contract.HookView{}
	}
	actions := func() []contract.Action { return view().Actions }
	t := newTurnOn(r.cli, r.async, r.win, rt.Name, newPendingAction(r.async, r.refresh), actions,
		reviewOf(r.cli, actions, hookReviewed), r.reload)
	name := rt.Name
	t.elsewhere = func() { r.review(name) }
	r.turning[key] = t
	return t
}

func (r *Hooks) streamRow(w contract.StreamView) fyne.CanvasObject {
	name := container.NewHBox(rowTitle(w.Name), tag(w.Summary, healthColours[w.Health]))
	body := lines(name, secondary(w.ModeText), secondary(w.ListText))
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
