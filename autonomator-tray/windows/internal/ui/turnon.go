package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
)

// turnOn is turning something on (an LLM routine, a program, a hook):
// `trust --yes --resume` (a hook's also trusts its watcher). Trusted, that's
// only resuming, done at once; otherwise it's confirmed in one review, read
// from `trust --check`, in a dialog over the window, with the sign-ins the
// review says are still needed done from it. Every failure shows in the
// review: nothing fails silently. It mirrors autonomator-ui's TurnOn and
// TurnOnSheet.
type turnOn struct {
	cli   cli.CLI
	async Async
	win   fyne.Window
	name  string
	hook  bool
	// pending is the window's: turning on is one of its actions, until the
	// window reads it as on (can no longer offers turn-on). trusted is
	// whether there's nothing to trust (the window's detail says); summary
	// is what it does, in a line; turnedOn reads it again once it's on.
	pending  *pendingAction
	can      func(string) bool
	trusted  func() bool
	summary  func() string
	turnedOn func()

	// showing is whether the review shows, in dialog, with its one confirm
	// (kept across redraws, so a click on it is never lost).
	showing     bool
	dialog      *modal
	confirmB    *widget.Button
	review      *cli.TrustOutput
	loadError   string
	err         string
	signingIn   string
	signInError string
	detailsOpen bool
	// granter is Grant… for the permissions it needs that aren't allowed;
	// polling, whether the review is read again while it waits for one.
	granter *granter
	polling bool
}

func newTurnOn(c cli.CLI, async Async, win fyne.Window, name string, hook bool, pending *pendingAction, can func(string) bool,
	trusted func() bool, summary func() string, turnedOn func()) *turnOn {
	t := &turnOn{cli: c, async: async, win: win, name: name, hook: hook, pending: pending, can: can, trusted: trusted, summary: summary, turnedOn: turnedOn}
	t.granter = newGranter(c, async, t.update, t.load)
	return t
}

// title is its button's: Turn On, or Turn On… when a review follows.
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

// update draws the window and an open review again.
func (t *turnOn) update() {
	t.pending.redraw()
	if t.dialog == nil {
		return
	}
	t.dialog.show(t.view())
	title := "Trust and Turn On"
	if t.review != nil {
		title = t.review.ConfirmTitle()
	}
	t.confirmB.SetText(title)
	if t.review == nil || t.working() {
		t.confirmB.Disable()
	} else {
		t.confirmB.Enable()
	}
}

// open shows the review, read afresh.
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

// waitingForPermission is whether the review shows a permission that isn't
// allowed yet.
func (t *turnOn) waitingForPermission() bool {
	return t.review != nil && len(cli.BlockingPermissions(t.review.Permissions)) > 0
}

// statusChanged reads an open review again (the scheduler recorded a
// permission, say).
func (t *turnOn) statusChanged() {
	if t.showing {
		t.load()
	}
}

// poll reads the review again now and then while it's open and waits for
// a permission, so its row turns allowed by itself.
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

// start is Turn On: at once when there's nothing to trust, else its review.
func (t *turnOn) start() {
	t.err = ""
	if t.trusted() {
		t.confirm()
		return
	}
	t.open()
}

// review opens the review when there's something to trust (a window opened
// to turn it on): resuming waits for a click.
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
		var review cli.TrustOutput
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

// confirm trusts what the review showed and turns it on: Turning On… until
// the window reads it as on. The review closes once it's on, and why it
// couldn't shows in it (opened, if it wasn't).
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

// signIn signs in where the review says one is still needed (`auth login
// <name> --browser`, waiting while I do), then reads the review again.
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

// view is the review: what it does in a line, what to weigh, what it still
// needs before it works, and its details folded underneath.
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
		// What it needs before it works: the permissions the OS hasn't
		// allowed yet, and the sign-ins.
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
		if w := r.WatcherToTrust(); w != nil {
			objects = append(objects, inset(secondary("Its watcher, "+w.Name+", is trusted with it: it's what tells "+
				r.Routine+" something happened.")))
		}
		if w := r.MissingWatcher(); w != nil {
			why := w.Untrusted
			if why == "" {
				why = "no such watcher"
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
			if w := r.WatcherToTrust(); w != nil {
				details = append(details, divider(), cardTitle("Its watcher, "+w.Name))
				if w.Description != "" {
					details = append(details, infoRow("Watches", text(w.Description)))
				}
				details = append(details, executableRows(*w.Program, nil, false)...)
				details = append(details, changedRows(w.Changes)...)
			}
			objects = append(objects, padded(0, 4, rowInset-8, rowInset-8, card(true, details...)))
		}
	}
	if t.err != "" {
		objects = append(objects, padded(4, 0, rowInset, rowInset, errorRow(t.err)))
	}
	if r != nil {
		if wontRun := cli.WontRunText(r.Permissions); wontRun != "" {
			// It can be turned on now; it says plainly it won't run yet.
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
