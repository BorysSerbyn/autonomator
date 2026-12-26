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
	aside      Async
	openHook   func(name string)
	review     func(name string)
	openStream func(name string)
	turning    map[string]*turnOn
	now        func() time.Time

	words         contract.Section
	streamWords   contract.Section
	hooks         []contract.HookView
	streams       []contract.StreamView
	status        *contract.RunStatus
	streamsError  string
	streamsLoaded bool
	generation    int

	scroll *container.Scroll
}

func NewHooks(c cli.CLI, win fyne.Window, async, aside Async, status *contract.RunStatus, openHook, review, openStream func(string)) *Hooks {
	r := &Hooks{cli: c, win: win, async: async, aside: aside, status: status, openHook: openHook, review: review, openStream: openStream,
		now: time.Now, turning: map[string]*turnOn{}}
	r.scroll = container.NewVScroll(container.NewVBox())
	return r
}

func (r *Hooks) Content() fyne.CanvasObject { return r.scroll }

func (r *Hooks) Load() {
	if r.status != nil {
		r.reload(nil)
	}
}

func (r *Hooks) reload(then func()) {
	r.generation++
	mine := r.generation
	r.aside(func() func() {
		streams, serr := r.cli.StreamsList(cli.StreamsListFlags{})
		return func() {
			if mine != r.generation {
				if then != nil {
					then()
				}
				return
			}
			r.streamsError = ""
			if serr != nil {
				r.streamsError = serr.Error()
			} else {
				r.streams = streams
			}
			r.streamsLoaded = true
			r.refresh()
			if then != nil {
				then()
			}
		}
	})
}

func (r *Hooks) Update(s *contract.RunStatus) {
	shown := shownChanged(r.status, s, r.now())
	r.status = s
	if shown {
		r.refresh()
		r.Load()
	}
}

func (r *Hooks) UpdateWords(sections []contract.Section) {
	r.words, r.streamWords = wordsOf(sections, "automations"), wordsOf(sections, "streams")
	r.refresh()
}

func (r *Hooks) UpdateRows(rows []contract.HookView) {
	if !reflect.DeepEqual(rows, r.hooks) {
		r.hooks = rows
		r.refresh()
	}
}

func (r *Hooks) refresh() {
	setContent(r.scroll, padded(16, 16, 16, 16, r.render()))
}

func (r *Hooks) render() fyne.CanvasObject {
	box := container.NewVBox(r.header())
	if r.status != nil && !tray.Responding(r.status, r.now()) {
		box.Add(banner(r.words.StaleTitle, r.words.StaleText))
	}
	if r.hooks == nil {
		box.Add(spinner())
	} else {
		for _, o := range grouped(r.hooks, func(rt contract.HookView) string { return rt.Remote }, r.status, r.words.Empty, r.row, listDivider) {
			box.Add(o)
		}
	}
	box.Add(padded(8, 0, 0, 0, heading(r.streamWords.Title, false)))
	switch {
	case r.streamsError != "":
		box.Add(banner(r.streamWords.ErrorTitle, r.streamsError))
	case r.streamsLoaded:
		for _, o := range grouped(r.streams, func(w contract.StreamView) string { return w.Remote }, r.status, r.streamWords.Empty, r.streamRow, divider) {
			box.Add(o)
		}
	default:
		box.Add(spinner())
	}
	if r.words.Footer != "" {
		box.Add(rich(r.words.Footer))
	}
	return box
}

func (r *Hooks) header() fyne.CanvasObject {
	title := lines(pageTitle(r.words.Title))
	if r.words.Subtitle != "" {
		title.Add(secondary(r.words.Subtitle))
	}
	if tray.Responding(r.status, r.now()) {
		title.Add(secondary(cli.Head(r.status).Summary))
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
