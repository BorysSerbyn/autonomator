package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type turnOn struct {
	cli      cli.CLI
	async    Async
	win      fyne.Window
	name     string
	hook     bool
	pending  *pendingAction
	can      func(string) bool
	trusted  func() bool
	summary  func() string
	turnedOn func()

	showing     bool
	dialog      *modal
	confirmB    *widget.Button
	review      *contract.HookView
	loadError   string
	err         string
	signingIn   string
	signInError string
	detailsOpen bool
	granter     *granter
	polling     bool
}

func newTurnOn(c cli.CLI, async Async, win fyne.Window, name string, hook bool, pending *pendingAction, can func(string) bool,
	trusted func() bool, summary func() string, turnedOn func()) *turnOn {
	t := &turnOn{cli: c, async: async, win: win, name: name, hook: hook, pending: pending, can: can, trusted: trusted, summary: summary, turnedOn: turnedOn}
	t.granter = newGranter(c, async, t.update, t.load)
	return t
}

func (t *turnOn) title() string {
	switch {
	case t.working() && !t.showing:
		return "Turning On…"
	case t.trusted():
		return "Turn On"
	}
	return "Turn On…"
}

func (t *turnOn) working() bool { return t.pending.action == "turn-on" }

func (t *turnOn) update() {
	t.pending.redraw()
	if t.dialog == nil {
		return
	}
	t.dialog.show(t.view())
	title := "Trust and Turn On"
	if t.review != nil {
		title = cli.ConfirmTitle(*t.review)
	}
	t.confirmB.SetText(title)
	if t.review == nil || t.working() {
		t.confirmB.Disable()
	} else {
		t.confirmB.Enable()
	}
}

func (t *turnOn) open() {
	if t.dialog == nil {
		t.showing = true
		t.confirmB = widget.NewButton("Trust and Turn On", t.confirm)
		t.confirmB.Importance = widget.HighImportance
		t.dialog = showModal(t.win, "Turn on "+t.name, []fyne.CanvasObject{widget.NewButton("Cancel", t.cancel), t.confirmB},
			func() { t.showing, t.dialog = false, nil })
	}
	t.load()
	t.update()
}

func (t *turnOn) waitingForPermission() bool {
	return t.review != nil && len(cli.BlockingPermissions(t.review.Permissions)) > 0
}

func (t *turnOn) statusChanged() {
	if t.showing {
		t.load()
	}
}

func (t *turnOn) poll() {
	if t.polling {
		return
	}
	t.polling = true
	pollPermissions(t.async, func() bool {
		if t.showing && t.waitingForPermission() {
			return true
		}
		t.polling = false
		return false
	}, t.load)
}

func (t *turnOn) start() {
	t.err = ""
	if t.trusted() {
		t.confirm()
		return
	}
	t.open()
}

func (t *turnOn) startReview() {
	if !t.trusted() {
		t.start()
	}
}

func (t *turnOn) cancel() {
	if t.dialog != nil {
		t.dialog.hide()
	}
	t.pending.redraw()
}

func (t *turnOn) load() {
	t.loadError = ""
	t.async(func() func() {
		var review contract.HookView
		var err error
		if t.hook {
			review, err = t.cli.HookTrustCheck(t.name)
		} else {
			review, err = t.cli.TrustCheck(t.name)
		}
		return func() {
			if err != nil {
				t.loadError = err.Error()
			} else {
				t.review = &review
				t.granter.saw(review.Permissions)
				if t.showing && t.waitingForPermission() {
					t.poll()
				}
			}
			t.update()
		}
	})
}

func (t *turnOn) confirm() {
	t.err = ""
	t.pending.run("turn-on", "Turning On…", func() bool { return !t.can("turn-on") }, func() error {
		if t.hook {
			return t.cli.TrustHook(t.name, true)
		}
		return t.cli.TurnOn(t.name)
	}, func(err error) {
		if err != nil {
			t.err = err.Error()
			t.open()
			return
		}
		t.review = nil
		if t.dialog != nil {
			t.dialog.hide()
		}
		t.turnedOn()
	})
	t.update()
}

func (t *turnOn) signIn(name, kind string) {
	t.signingIn = name
	t.update()
	t.async(func() func() {
		err := t.cli.SignIn(name, kind)
		return func() {
			t.signingIn, t.signInError = "", ""
			if err != nil {
				t.signInError = err.Error()
			}
			t.load()
			t.update()
		}
	})
}

func (t *turnOn) view() fyne.CanvasObject {
	var objects []fyne.CanvasObject
	inset := func(o fyne.CanvasObject) fyne.CanvasObject { return padded(2, 2, rowInset-8, rowInset-8, o) }
	if s := t.summary(); s != "" {
		objects = append(objects, inset(text(s)))
	}
	r := t.review
	switch {
	case r == nil && t.loadError != "":
		objects = append(objects, inset(errorRow(t.loadError)), inset(right(widget.NewButton("Try Again", t.load))))
	case r == nil:
		objects = append(objects, inset(container.NewHBox(spinner(), quiet("Reading what it can reach…"))))
	default:
		for _, w := range r.Warnings {
			objects = append(objects, padded(4, 2, rowInset-8, rowInset-8, warning("Before you turn it on", w)))
		}
		objects = append(objects, t.granter.rows(cli.BlockingPermissions(r.Permissions))...)
		for _, need := range r.SignIns {
			n, kind := need.Name, need.Kind
			var action fyne.CanvasObject
			if t.signingIn == n {
				action = container.NewHBox(spinner(), quiet("In your browser…"))
			} else {
				b := widget.NewButton("Sign In…", func() { t.signIn(n, kind) })
				if t.signingIn != "" {
					b.Disable()
				}
				action = b
			}
			objects = append(objects, inset(container.NewBorder(nil, nil, widget.NewIcon(theme.AccountIcon()), action,
				widget.NewLabel(n+" needs signing in"))))
		}
		if len(r.SignIns) > 0 {
			if t.signInError != "" {
				objects = append(objects, inset(errorRow(t.signInError)))
			}
			objects = append(objects, inset(secondary("It can be turned on now; it works once signed in.")))
		}
		if w := r.Stream; w != nil && w.TrustedToo {
			objects = append(objects, inset(secondary("Its stream, "+w.Name+", is trusted with it: it's what tells "+
				r.Name+" something happened.")))
		}
		for _, a := range appsTrustedToo(r.Apps) {
			objects = append(objects, inset(secondary("Its app, "+a.Name+", is trusted with it: its scripts check whether it's running, start it and stop it.")))
		}
		if w := r.Stream; w != nil && !w.Trusted && !w.TrustedToo {
			why := w.Untrusted
			if why == "" {
				why = "no such stream"
			}
			objects = append(objects, inset(errorRow("It listens to "+w.Name+": "+why+". It hears nothing until there is one.")))
		}
		if r.ToolsError != "" {
			objects = append(objects, inset(errorRow("Couldn't check which of its tools write: "+r.ToolsError)))
		}
		objects = append(objects, newDisclosure(t.detailsOpen, false, func() {
			t.detailsOpen = !t.detailsOpen
			t.update()
		}, widget.NewLabel("Details")))
		if t.detailsOpen {
			details := trustReview(*r, "", "", nil, false, nil)
			if w := r.Stream; w != nil && w.TrustedToo && w.Program != nil {
				details = append(details, divider(), cardTitle("Its stream, "+w.Name))
				if w.Description != "" {
					details = append(details, infoRow("Watches", text(w.Description)))
				}
				details = append(details, executableRows(*w.Program, nil, false)...)
				details = append(details, changedRows(w.Changes)...)
			}
			for _, a := range appsTrustedToo(r.Apps) {
				details = append(details, divider(), cardTitle("Its app, "+a.Name))
				details = append(details, scriptRow("Running", a.RunningScript)...)
				details = append(details, scriptRow("Start", a.Start)...)
				details = append(details, scriptRow("Stop", a.Stop)...)
				details = append(details, changedRows(a.Changes)...)
			}
			objects = append(objects, padded(0, 4, rowInset-8, rowInset-8, card(true, details...)))
		}
	}
	if t.err != "" {
		objects = append(objects, padded(4, 0, rowInset, rowInset, errorRow(t.err)))
	}
	if r != nil {
		if wontRun := cli.WontRunText(r.Permissions); wontRun != "" {
			l := text(wontRun)
			l.Importance = widget.WarningImportance
			objects = append(objects, padded(4, 0, rowInset-8, rowInset-8, l))
		}
	}
	if t.working() {
		objects = append(objects, container.NewHBox(spinner(), quiet("Turning it on…")))
	}
	return container.NewVBox(objects...)
}

func appsTrustedToo(apps []contract.AppView) []contract.AppView {
	var out []contract.AppView
	for _, a := range apps {
		if a.TrustedToo {
			out = append(out, a)
		}
	}
	return out
}

func scriptRow(label string, s *contract.ExternalAppScript) []fyne.CanvasObject {
	if s == nil {
		return nil
	}
	return []fyne.CanvasObject{infoRow(label, mono(s.Path), checksumLine(s.Checksum))}
}
