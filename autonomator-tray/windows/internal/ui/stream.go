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
	cli         cli.CLI
	async       Async
	name        string
	now         func() time.Time
	confirm     func(title, message, action string, yes func())
	deleted     func()
	openRoutine func(string)

	detail              *contract.StreamView
	loadError           string
	status              *contract.RunStatus
	review              *contract.StreamView
	trustError          string
	signingIn           bool
	signInError         string
	actionError         string
	pending             *pendingAction
	granter             *granter
	watchingPermissions bool

	scroll *container.Scroll
}

func NewStream(c cli.CLI, win fyne.Window, async Async, name string, deleted func(), openRoutine func(string)) *Stream {
	w := &Stream{cli: c, async: async, name: name, now: time.Now, deleted: deleted, openRoutine: openRoutine}
	w.granter = newGranter(c, async, w.refresh, w.Load)
	w.pending = newPendingAction(async, w.refresh)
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
				w.granter.saw(d.Permissions)
				w.watchPermissions()
				if cli.Can(d.Actions, "turn-on") && w.review == nil {
					w.loadTrust()
				}
			}
			w.refresh()
		}
	})
}

func (w *Stream) Update(s *contract.RunStatus) {
	changed := !sameListeners(w.name, w.status, s)
	shown := shownChanged(w.status, s, w.now())
	w.status = s
	if shown {
		w.refresh()
	}
	if changed {
		w.Load()
	}
}

func (w *Stream) watchPermissions() {
	if w.watchingPermissions || len(cli.BlockingPermissions(w.detail.Permissions)) == 0 {
		return
	}
	w.watchingPermissions = true
	pollPermissions(w.async, func() bool {
		w.watchingPermissions = w.detail != nil && len(cli.BlockingPermissions(w.detail.Permissions)) > 0
		return w.watchingPermissions
	}, w.Load)
}

func sameListeners(stream string, a, b *contract.RunStatus) bool {
	shape := func(s *contract.RunStatus) string {
		if s == nil {
			return ""
		}
		var out []string
		for _, h := range s.Routines {
			if h.Stream != stream {
				continue
			}
			id := ""
			if h.LastRun != nil {
				id = h.LastRun.ID + h.LastRun.Outcome
			}
			out = append(out, h.Name+"|"+h.Problem+"|"+id)
		}
		return strings.Join(out, "\n")
	}
	return shape(a) == shape(b)
}

func (w *Stream) loadTrust() {
	w.async(func() func() {
		var review contract.StreamView
		err := w.cli.Act(&review, w.actions(), "review")
		return func() {
			if err != nil {
				w.trustError = err.Error()
			} else {
				w.review, w.trustError = &review, ""
			}
			w.refresh()
		}
	})
}

func (w *Stream) trust() {
	w.pending.run("trust", "Trusting…", func() bool { return w.detail != nil && w.detail.Trusted },
		w.act("turn-on"), func(err error) {
			if err != nil {
				w.trustError = err.Error()
				return
			}
			w.trustError, w.review = "", nil
			w.Load()
		})
}

func (w *Stream) signIn() {
	w.signingIn = true
	w.refresh()
	w.async(func() func() {
		err := w.cli.SignInWith(w.actions())
		return func() {
			w.signingIn, w.signInError = false, ""
			if err != nil {
				w.signInError = err.Error()
			}
			w.Load()
			if w.review != nil {
				w.loadTrust()
			}
			w.refresh()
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
	w.confirm("Delete "+w.name+"?",
		"Its copy, settings, trust, secrets and state are deleted. The hooks listening to it stay, and hear nothing.", "Delete",
		func() {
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
	if !d.Trusted {
		why := "It doesn't run, and the hooks listening hear nothing, until it's trusted."
		if d.Untrusted != "" {
			why = d.Untrusted + ". " + why
		}
		box.Add(banner("Not trusted", why))
	}
	if b := w.granter.banner(w.name, d.Permissions); b != nil {
		box.Add(b)
	}
	objects := []fyne.CanvasObject{card(false, w.state()...)}
	if c := w.granter.card(d.Permissions); c != nil {
		objects = append(objects, c)
	}
	objects = append(objects, card(false, w.events()...), card(false, w.hooks()...), card(false, w.access()...),
		descriptionFile(sourceFile{title: "Stream file", description: d.Description, path: d.Path, source: d.Source,
			update: w.cli.Command + " streams update " + d.Name + " --from <folder>/stream.yaml"}))
	for _, o := range objects {
		box.Add(o)
	}
	return box
}

func (w *Stream) header() fyne.CanvasObject {
	title := lines(pageTitle(w.name))
	if d := w.detail; d != nil {
		line := container.NewHBox(quiet(modeText(*d)))
		for _, t := range streamTags(*d) {
			line.Add(t)
		}
		title.Add(line)
		if d.Remote != "" {
			title.Add(remoteNote(d.Remote))
		}
	}
	var buttons []*widget.Button
	if d := w.detail; d != nil {
		buttons = append(buttons, offer(toggle(w.can, w.pending, w.pending.title("Turn On", "trust"), w.trust, w.setPaused), !w.can("turn-on") || w.review != nil))
	}
	buttons = append(buttons, offer(widget.NewButtonWithIcon("Delete…", theme.DeleteIcon(), w.askDelete), w.can("delete")))
	return container.NewBorder(nil, nil, nil, container.NewCenter(buttonRow(buttons, w.pending.busy() || w.detail == nil)), title)
}

func (w *Stream) state() []fyne.CanvasObject {
	d := w.detail
	at := func(t *time.Time) fyne.CanvasObject {
		if t == nil {
			return quiet("Never")
		}
		return widget.NewLabel(when(*t, w.now()))
	}
	mode := []fyne.CanvasObject{text(modeText(*d))}
	if d.Mode == "poll" && d.Timeout != "" {
		mode = append(mode, secondary("A poll may take "+d.Timeout+" before it's stopped."))
	}
	rows := []fyne.CanvasObject{cardTitle("How it runs"), divider(), infoRow("Mode", mode...)}
	if d.Mode == "poll" {
		rows = append(rows, infoRow("Last poll", at(d.LastPollAt)))
	} else {
		rows = append(rows, infoRow("Started", at(d.StartedAt)))
	}
	rows = append(rows, infoRow("Last event", at(d.LastEventAt)))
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
		rows = append(rows, divider(), padded(8, 8, 12, 12, secondary(hintText(d.Hint))))
	}
	for _, e := range d.Events {
		heard := "No hook acts on it"
		if len(e.Hooks) > 0 {
			heard = "Heard by " + strings.Join(e.Hooks, ", ")
		}
		rows = append(rows, divider(), padded(6, 6, 12, 12, container.NewVBox(
			container.NewHBox(widget.NewLabelWithStyle(e.Label, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), mono(e.Type)),
			secondary(heard))))
	}
	return rows
}

func hintText(hint string) string {
	if hint == "" {
		return ""
	}
	s := strings.ToUpper(hint[:1]) + hint[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

func (w *Stream) hooks() []fyne.CanvasObject {
	d := w.detail
	rows := []fyne.CanvasObject{cardTitle("Hooks listening", quiet(plural(len(d.Hooks), "hook", "hooks")))}
	if len(d.Hooks) == 0 {
		rows = append(rows, divider(), padded(16, 16, 0, 0, container.NewCenter(quiet("No hook listens to it, so it doesn't run."))))
	}
	for _, name := range d.Hooks {
		health, summary, running := standing(cli.RoutineEntry(w.status, name), "", "", false)
		var trailing fyne.CanvasObject = container.NewHBox()
		if summary != "" {
			s := quiet(summary)
			if health == "error" {
				s.Importance = widget.DangerImportance
			}
			trailing = s
		}
		n := name
		row := container.NewBorder(nil, nil, healthDot(health, running, 10), trailing, widget.NewLabel(name))
		link := newLinkRow(func() { w.openRoutine(n) }, row)
		link.copies = []copyItem{{"Copy Status", summary}}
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
	program := d.Program
	var changes []string
	if w.review != nil {
		program, changes = w.review.Program, w.review.Changes
	}
	objects := []fyne.CanvasObject{cardTitle("What it runs", state), divider()}
	var signIn fyne.CanvasObject
	if w.can("sign-in") {
		signIn = signInRow(w.signingIn, w.signInError, w.signIn)
	}
	if program != nil {
		objects = append(objects, executableRows(*program, signIn, false)...)
	}
	objects = append(objects, changedRows(changes)...)
	switch {
	case w.trustError != "" && w.review == nil:
		objects = append(objects, padded(0, 8, rowInset, rowInset, container.NewBorder(nil, nil, nil,
			widget.NewButton("Try Again", w.loadTrust), errorRow(w.trustError))))
	case w.trustError != "":
		objects = append(objects, padded(0, 8, rowInset, rowInset, errorRow(w.trustError)))
	case w.can("turn-on") && w.review == nil:
		objects = append(objects, padded(0, 8, rowInset, rowInset, container.NewHBox(spinner(), quiet("Reading what it runs…"))))
	}
	if w.can("turn-on") {
		objects = append(objects, divider(), padded(4, 4, rowInset, rowInset, secondary("Turning on a hook that listens to it trusts it too; Turn On trusts it alone.")))
	}
	return objects
}

func modeText(w contract.StreamView) string {
	if w.Mode != "poll" {
		return "Live"
	}
	if w.Interval == "" {
		return "Polled"
	}
	return "Polled every " + w.Interval
}

func streamTags(w contract.StreamView) []fyne.CanvasObject {
	tags := []fyne.CanvasObject{tag("Trusted", successColour)}
	if !w.Trusted {
		tags[0] = tag("Not trusted", theme.ColorNameWarning)
	}
	if !w.Enabled {
		tags = append(tags, tag("Paused", ""))
	}
	if w.Error != "" {
		tags = append(tags, tag("Failing", theme.ColorNameError))
	}
	return tags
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
