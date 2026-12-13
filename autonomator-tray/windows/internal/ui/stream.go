package ui

import (
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type Stream struct {
	cli      cli.CLI
	async    Async
	name     string
	now      func() time.Time
	confirm  func(title, message, action string, yes func())
	deleted  func()
	openHook func(string)

	detail              *contract.StreamView
	loadError           string
	status              *contract.RunStatus
	signingIn           bool
	signInError         string
	actionError         string
	pending             *pendingAction
	turnOn              *turnOn
	granter             *granter
	watchingPermissions bool

	scroll *container.Scroll
}

func NewStream(c cli.CLI, win fyne.Window, async Async, name string, deleted func(), openHook func(string)) *Stream {
	w := &Stream{cli: c, async: async, name: name, now: time.Now, deleted: deleted, openHook: openHook}
	w.granter = newGranter(c, async, w.refresh, w.Load)
	w.pending = newPendingAction(async, w.refresh)
	w.turnOn = newTurnOn(c, async, win, name, w.pending, w.actions, w.standing, reviewOf(c, w.actions, streamReviewed), w.Load)
	w.confirm = confirmDialog(win)
	w.scroll = container.NewVScroll(container.NewVBox())
	w.refresh()
	return w
}

func (w *Stream) actions() []contract.Action {
	if w.detail == nil {
		return nil
	}
	return w.detail.Actions
}

func (w *Stream) standing() (bool, []contract.DependencyRow) {
	if w.detail == nil {
		return false, nil
	}
	return w.detail.Trusted, w.detail.Dependencies
}

func (w *Stream) can(action string) bool { return cli.Can(w.actions(), action) }

func (w *Stream) act(action string) func() error {
	return func() error { return w.cli.Act(nil, w.actions(), action) }
}

func (w *Stream) Content() fyne.CanvasObject { return w.scroll }

func (w *Stream) Load() {
	w.async(func() func() {
		d, err := w.cli.Stream(w.name)
		return func() {
			if err != nil {
				w.loadError = err.Error()
			} else {
				w.detail, w.loadError = &d, ""
				w.pending.settle()
				w.granter.saw(d.Dependencies)
				w.watchPermissions()
			}
			w.refresh()
		}
	})
}

func (w *Stream) Update(s *contract.RunStatus) {
	changed := false
	if w.detail != nil {
		for _, d := range w.detail.Dependents {
			changed = changed || entryChanged(w.status, s, d.Name)
		}
	}
	shown := shownChanged(w.status, s, w.now())
	w.status = s
	if shown {
		w.refresh()
	}
	if changed {
		w.Load()
		w.turnOn.statusChanged()
	}
}

func (w *Stream) watchPermissions() {
	if w.watchingPermissions || !blocked(w.detail.Dependencies) {
		return
	}
	w.watchingPermissions = true
	pollPermissions(w.async, func() bool {
		w.watchingPermissions = w.detail != nil && blocked(w.detail.Dependencies)
		return w.watchingPermissions
	}, w.Load)
}

func (w *Stream) signIn() {
	w.signingIn = true
	w.refresh()
	w.async(func() func() {
		err := w.cli.Act(nil, w.actions(), "sign-in")
		return func() {
			w.signingIn, w.signInError = false, ""
			if err != nil {
				w.signInError = err.Error()
			}
			w.Load()
		}
	})
}

func (w *Stream) control(action, label string, until func() bool, work func() error, then func()) {
	w.pending.run(action, label, until, work, func(err error) {
		if err != nil {
			w.actionError = err.Error()
			return
		}
		w.actionError = ""
		then()
	})
}

func (w *Stream) setPaused(paused bool) {
	action, label := "resume", "Resuming…"
	if paused {
		action, label = "pause", "Pausing…"
	}
	w.control(action, label, func() bool { return w.detail != nil && w.detail.Enabled != paused },
		w.act(action), w.Load)
}

func (w *Stream) askDelete() {
	a, ok := cli.Find(w.actions(), "delete")
	if !ok || a.Confirm == nil {
		return
	}
	w.confirm(a.Confirm.Title, a.Confirm.Text, "Delete", func() {
		w.control("delete", "Deleting…", nil, w.act("delete"), w.deleted)
	})
}

func (w *Stream) refresh() {
	setContent(w.scroll, padded(16, 16, 16, 16, w.render()))
}

func (w *Stream) render() fyne.CanvasObject {
	box := container.NewVBox(w.header())
	if w.actionError != "" {
		box.Add(errorRow(w.actionError))
	}
	if w.loadError != "" && w.detail == nil {
		box.Add(banner("Couldn't read "+w.name, w.loadError))
	}
	d := w.detail
	if d == nil {
		if w.loadError == "" {
			box.Add(spinner())
		}
		return box
	}
	if d.Problem != "" {
		box.Add(banner(d.Problem, d.Fix))
	}
	if b := w.granter.banner(w.name, d.WontRun, d.Dependencies); b != nil {
		box.Add(b)
	}
	objects := []fyne.CanvasObject{card(false, w.state()...)}
	if c := w.granter.card(d.Dependencies); c != nil {
		objects = append(objects, c)
	}
	file := sourceFile{title: d.FileTitle, description: d.Description, path: d.Path, source: d.Source}
	if edit, ok := cli.Find(d.Actions, "edit"); ok {
		file.update = w.cli.Command + " " + strings.Join(edit.Command, " ") + " --from <folder>/stream.yaml"
	}
	objects = append(objects, card(false, w.events()...), card(false, w.hooks()...), card(false, w.access()...), descriptionFile(file))
	for _, o := range objects {
		box.Add(o)
	}
	return box
}

func (w *Stream) header() fyne.CanvasObject {
	title := lines(pageTitle(w.name))
	var health string
	if d := w.detail; d != nil {
		health = d.Health
		if d.Summary != "" {
			title.Add(headerSummary(d.Summary, d.Health == "error"))
		}
		if d.Remote != "" {
			title.Add(remoteNote(d.Remote))
		}
	}
	var buttons []*widget.Button
	if w.detail != nil {
		buttons = append(buttons, toggle(w.turnOn, w.can, w.pending, w.setPaused))
	}
	if a, ok := cli.Find(w.actions(), "delete"); ok {
		buttons = append(buttons, widget.NewButtonWithIcon(a.Label, theme.DeleteIcon(), w.askDelete))
	}
	return detailHeader(health, false, title, buttonRow(buttons, w.pending.busy() || w.detail == nil), false)
}

func (w *Stream) state() []fyne.CanvasObject {
	d := w.detail
	rows := []fyne.CanvasObject{cardTitle("How it runs"), divider(), infoRow("Mode", text(d.ModeText))}
	if d.Timeout != "" {
		rows = append(rows, infoRow("Timeout", text(d.Timeout)))
	}
	for _, at := range []struct {
		label string
		at    *time.Time
	}{{"Started", d.StartedAt}, {"Last poll", d.LastPollAt}, {"Last event", d.LastEventAt}} {
		if at.at != nil {
			rows = append(rows, infoRow(at.label, widget.NewLabel(when(*at.at, w.now()))))
		}
	}
	if d.Error != "" {
		failing := []fyne.CanvasObject{errorRow(d.Error)}
		if d.ErrorAt != nil {
			failing = append(failing, secondary("Since "+when(*d.ErrorAt, w.now())))
		}
		rows = append(rows, infoRow("Failing", failing...))
	}
	return append(rows, padded(0, 6, 0, 0, container.NewHBox()))
}

func (w *Stream) events() []fyne.CanvasObject {
	d := w.detail
	rows := []fyne.CanvasObject{cardTitle("Events it prints")}
	if d.Hint != "" {
		rows = append(rows, divider(), padded(8, 8, 12, 12, secondary(d.Hint)))
	}
	for _, e := range d.Events {
		rows = append(rows, divider(), padded(6, 6, 12, 12, container.NewVBox(
			container.NewHBox(widget.NewLabelWithStyle(e.Label, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), mono(e.Type)),
			secondary(e.HooksText))))
	}
	return rows
}

func (w *Stream) hooks() []fyne.CanvasObject {
	d := w.detail
	if len(d.Dependents) == 0 {
		return []fyne.CanvasObject{cardTitle(d.HooksTitle), divider(), padded(16, 16, 0, 0, container.NewCenter(quiet(d.HooksText)))}
	}
	rows := []fyne.CanvasObject{cardTitle(d.HooksTitle, quiet(d.HooksText))}
	for _, dep := range d.Dependents {
		var e contract.RunStatusEntry
		for _, st := range entries(w.status) {
			if st.Name == dep.Name {
				e = st
			}
		}
		var trailing fyne.CanvasObject = container.NewHBox()
		if e.Summary != "" {
			s := quiet(e.Summary)
			if e.Health == "error" {
				s.Importance = widget.DangerImportance
			}
			trailing = s
		}
		n := dep.Name
		row := container.NewBorder(nil, nil, healthDot(e.Health, e.Running, 10), trailing, widget.NewLabel(n))
		link := newLinkRow(func() { w.openHook(n) }, row)
		link.copies = []copyItem{{"Copy Status", e.Summary}}
		rows = append(rows, divider(), link)
	}
	return rows
}

func (w *Stream) access() []fyne.CanvasObject {
	d := w.detail
	state := tag("Trusted", successColour)
	if !d.Trusted {
		state = tag("Not trusted", theme.ColorNameWarning)
	}
	objects := []fyne.CanvasObject{cardTitle("What it runs", state), divider()}
	var signIn fyne.CanvasObject
	if w.can("sign-in") {
		signIn = signInRow(w.signingIn, w.signInError, w.signIn)
	}
	if d.Program != nil {
		objects = append(objects, executableRows(*d.Program, signIn, false)...)
	}
	objects = append(objects, changedRows(d.Changes)...)
	if w.can("turn-on") && d.TrustNote != "" {
		objects = append(objects, divider(), padded(4, 4, rowInset, rowInset, secondary(d.TrustNote)))
	}
	return objects
}

func warning(title, message string) fyne.CanvasObject {
	icon := widget.NewIcon(theme.NewWarningThemedResource(theme.WarningIcon()))
	bg := canvas.NewRectangle(tint(theme.ColorNameWarning, 26))
	bg.StrokeColor = tint(theme.ColorNameWarning, 77)
	bg.StrokeWidth = 1
	bg.CornerRadius = 10
	body := lines(heading(title, false), secondary(message))
	return container.NewStack(bg, padded(6, 6, 8, 8, container.NewBorder(nil, nil, container.NewVBox(icon), nil, body)))
}
