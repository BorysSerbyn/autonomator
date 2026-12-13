package ui

import (
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type reviewed struct {
	about        string
	warnings     []string
	problems     []contract.RunStatusProblem
	dependencies []contract.DependencyRow
	wontRun      string
	details      []fyne.CanvasObject
}

func routineReviewed(v contract.HookView) reviewed {
	return reviewed{about: v.About, warnings: v.Warnings, problems: v.Problems, dependencies: v.Dependencies,
		wontRun: v.WontRun, details: reach(v, nil)}
}

func streamReviewed(v contract.StreamView) reviewed {
	r := reviewed{about: v.Description, dependencies: v.Dependencies, wontRun: v.WontRun}
	if v.Problem != "" {
		r.problems = []contract.RunStatusProblem{{Text: v.Problem, Fix: v.Fix}}
	}
	if v.Program != nil {
		r.details = executableRows(*v.Program, nil, false)
	}
	r.details = append(r.details, changedRows(v.Changes)...)
	return r
}

func appReviewed(v contract.AppView) reviewed {
	r := reviewed{about: v.Description}
	if v.Problem != "" {
		r.problems = []contract.RunStatusProblem{{Text: v.Problem, Fix: v.Fix}}
	}
	r.details = append(r.details, scriptRow("Running", v.RunningScript)...)
	r.details = append(r.details, scriptRow("Start", v.Start)...)
	r.details = append(r.details, scriptRow("Stop", v.Stop)...)
	r.details = append(r.details, changedRows(v.Changes)...)
	return r
}

func reviewOf[V any](c cli.CLI, actions func() []contract.Action, of func(V) reviewed) func() (reviewed, error) {
	return func() (reviewed, error) {
		var v V
		err := c.Act(&v, actions(), "review")
		return of(v), err
	}
}

type turnOn struct {
	cli       cli.CLI
	async     Async
	win       fyne.Window
	name      string
	pending   *pendingAction
	actions   func() []contract.Action
	load      func() (reviewed, error)
	turnedOn  func()
	standing  func() (bool, []contract.DependencyRow)
	elsewhere func()
	verb      string

	showing     bool
	dialog      *modal
	confirmB    *widget.Button
	review      *reviewed
	loadError   string
	err         string
	detailsOpen bool
	signingIn   string
	signInError string
	granter     *granter
	polling     bool
}

func newTurnOn(c cli.CLI, async Async, win fyne.Window, name string, pending *pendingAction, actions func() []contract.Action,
	standing func() (bool, []contract.DependencyRow), load func() (reviewed, error), turnedOn func()) *turnOn {
	t := &turnOn{cli: c, async: async, win: win, name: name, pending: pending, actions: actions, standing: standing, load: load,
		turnedOn: turnedOn, verb: "turn-on"}
	t.granter = newGranter(c, async, t.update, t.reload)
	return t
}

func (t *turnOn) signInButton(v contract.SignInView) fyne.CanvasObject {
	a, ok := cli.Find(v.Actions, "sign-in")
	switch {
	case t.signingIn == v.Name:
		return container.NewHBox(spinner(), quiet("In your browser…"))
	case !ok:
		return nil
	}
	b := widget.NewButton(a.Label, func() {
		t.signingIn, t.signInError = v.Name, ""
		t.update()
		t.async(func() func() {
			err := t.cli.Take(nil, a)
			return func() {
				t.signingIn = ""
				if err != nil {
					t.signInError = err.Error()
				}
				t.reload()
				t.update()
			}
		})
	})
	if t.signingIn != "" {
		b.Disable()
	}
	return b
}

func (t *turnOn) action() (contract.Action, bool) { return cli.Find(t.actions(), t.verb) }

func (t *turnOn) busyText() string {
	if t.verb == "turn-on" {
		return "Turning On…"
	}
	return "Trusting…"
}

func (t *turnOn) offered() bool {
	_, ok := t.action()
	return ok
}

func (t *turnOn) title() string {
	a, _ := t.action()
	if t.working() && !t.showing {
		return t.busyText()
	}
	return a.Label
}

func (t *turnOn) button() *widget.Button {
	if !t.offered() {
		return nil
	}
	b := widget.NewButtonWithIcon(t.title(), theme.ConfirmIcon(), t.start)
	b.Importance = widget.HighImportance
	if t.working() {
		b.Disable()
	}
	return b
}

func (t *turnOn) working() bool { return t.pending.action == t.verb }

func (t *turnOn) update() {
	t.pending.redraw()
	if t.dialog == nil {
		return
	}
	t.dialog.show(t.view())
	a, _ := t.action()
	label := strings.TrimSuffix(a.Label, "…")
	if a.Confirm != nil && a.Confirm.Title != "" {
		label = a.Confirm.Title
	}
	t.confirmB.SetText(label)
	if t.review == nil || t.working() {
		t.confirmB.Disable()
	} else {
		t.confirmB.Enable()
	}
}

func (t *turnOn) open() {
	if t.dialog == nil {
		t.showing = true
		t.confirmB = widget.NewButton("", t.confirm)
		t.confirmB.Importance = widget.HighImportance
		title := "Turn on " + t.name
		if a, _ := t.action(); t.verb != "turn-on" {
			title = strings.TrimSuffix(a.Label, "…") + " " + t.name
		}
		t.dialog = showModal(t.win, title, []fyne.CanvasObject{widget.NewButton("Cancel", t.cancel), t.confirmB},
			func() { t.showing, t.dialog = false, nil })
	}
	t.reload()
	t.update()
}

func (t *turnOn) waitingForPermission() bool {
	return t.review != nil && blocked(t.review.dependencies)
}

func (t *turnOn) statusChanged() {
	if t.showing {
		t.reload()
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
	}, t.reload)
}

func (t *turnOn) needsReview() bool {
	a, ok := t.action()
	if !ok {
		return false
	}
	trusted, deps := t.standing()
	return a.Review || !trusted || slices.ContainsFunc(deps, func(d contract.DependencyRow) bool { return d.TrustedToo })
}

func (t *turnOn) start() {
	t.err = ""
	switch {
	case !t.needsReview():
		t.confirm()
	case t.elsewhere != nil:
		t.elsewhere()
	default:
		t.open()
	}
}

func (t *turnOn) startReview() {
	if t.needsReview() {
		t.open()
	}
}

func (t *turnOn) cancel() {
	if t.dialog != nil {
		t.dialog.hide()
	}
	t.pending.redraw()
}

func (t *turnOn) reload() {
	t.loadError = ""
	t.async(func() func() {
		r, err := t.load()
		return func() {
			if err != nil {
				t.loadError = err.Error()
			} else {
				t.review = &r
				t.granter.saw(r.dependencies)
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
	t.pending.run(t.verb, t.busyText(), func() bool { return !t.offered() }, func() error {
		return t.cli.Act(nil, t.actions(), t.verb)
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

func (t *turnOn) view() fyne.CanvasObject {
	var objects []fyne.CanvasObject
	inset := func(o fyne.CanvasObject) fyne.CanvasObject { return padded(2, 2, rowInset-8, rowInset-8, o) }
	r := t.review
	switch {
	case r == nil && t.loadError != "":
		objects = append(objects, inset(errorRow(t.loadError)), inset(right(widget.NewButton("Try Again", t.reload))))
	case r == nil:
		objects = append(objects, inset(container.NewHBox(spinner(), quiet("Reading what it can reach…"))))
	default:
		if r.about != "" {
			objects = append(objects, inset(text(r.about)))
		}
		for _, w := range r.warnings {
			objects = append(objects, padded(4, 2, rowInset-8, rowInset-8, warning("Before you turn it on", w)))
		}
		objects = append(objects, t.granter.rows(permissions(r.dependencies, blocks))...)
		details := append([]fyne.CanvasObject{}, r.details...)
		for _, row := range r.dependencies {
			switch {
			case row.SignIn != nil && !row.SignIn.SignedIn:
				objects = append(objects, inset(container.NewBorder(nil, nil, widget.NewIcon(theme.AccountIcon()), t.signInButton(*row.SignIn),
					lines(widget.NewLabel(row.Name+" needs signing in"),
						secondary("It can be turned on now; it works once signed in.")))))
			case row.TrustedToo:
				objects = append(objects, inset(secondary(row.TrustedTooText)))
				details = append(details, trustedTooRows(row)...)
			}
		}
		if t.signInError != "" {
			objects = append(objects, inset(errorRow(t.signInError)))
		}
		for _, p := range r.problems {
			if !p.Untrusted {
				objects = append(objects, inset(errorRow(p.Text)))
			}
		}
		objects = append(objects, newDisclosure(t.detailsOpen, false, func() {
			t.detailsOpen = !t.detailsOpen
			t.update()
		}, widget.NewLabel("Details")))
		if t.detailsOpen {
			objects = append(objects, padded(0, 4, rowInset-8, rowInset-8, card(true, details...)))
		}
		if r.wontRun != "" {
			l := text(r.wontRun)
			l.Importance = widget.WarningImportance
			objects = append(objects, padded(4, 0, rowInset-8, rowInset-8, l))
		}
	}
	if t.err != "" {
		objects = append(objects, padded(4, 0, rowInset, rowInset, errorRow(t.err)))
	}
	if t.working() {
		busy := t.busyText()
		if t.verb == "turn-on" {
			busy = "Turning it on…"
		}
		objects = append(objects, container.NewHBox(spinner(), quiet(busy)))
	}
	return container.NewVBox(objects...)
}

func trustedTooRows(row contract.DependencyRow) []fyne.CanvasObject {
	rows := []fyne.CanvasObject{divider(), cardTitle("Its " + row.Called + ", " + row.Name)}
	if w := row.Stream; w != nil {
		if w.Description != "" {
			rows = append(rows, infoRow("Watches", text(w.Description)))
		}
		if w.Program != nil {
			rows = append(rows, executableRows(*w.Program, nil, false)...)
		}
		rows = append(rows, changedRows(w.Changes)...)
	}
	if a := row.App; a != nil {
		rows = append(rows, scriptRow("Running", a.RunningScript)...)
		rows = append(rows, scriptRow("Start", a.Start)...)
		rows = append(rows, scriptRow("Stop", a.Stop)...)
		rows = append(rows, changedRows(a.Changes)...)
	}
	return rows
}

func scriptRow(label string, s *contract.ExternalAppScript) []fyne.CanvasObject {
	if s == nil {
		return nil
	}
	return []fyne.CanvasObject{infoRow(label, mono(s.Path), checksumLine(s.Checksum))}
}

func reach(v contract.HookView, signIn fyne.CanvasObject) []fyne.CanvasObject {
	var objects []fyne.CanvasObject
	if v.ToolsError != "" {
		objects = append(objects, infoRow("Tools", errorRow("Couldn't check which of its tools write: "+v.ToolsError)))
	}
	if v.Program != nil {
		objects = append(objects, executableRows(*v.Program, signIn, true)...)
	}
	var plugins []string
	for _, row := range v.Dependencies {
		if row.Plugin != nil {
			plugins = append(plugins, row.Name)
		}
	}
	if len(plugins) > 0 {
		objects = append(objects, padded(6, 0, 0, 0, infoRow("Plugins", chips(plugins, nil))))
	}
	if len(v.Tools) > 0 {
		writes := map[string]bool{}
		for _, t := range v.CheckedTools {
			if t.ReadOnly == nil || !*t.ReadOnly {
				writes[t.Name] = true
			}
		}
		tools := []fyne.CanvasObject{chips(v.Tools, writes)}
		if len(writes) > 0 {
			tools = append(tools, secondary("Tinted tools write (they're intercepted in dry runs)."))
		}
		objects = append(objects, infoRow("Tools", tools...))
	}
	if len(v.BuiltinTools) > 0 {
		objects = append(objects, infoRow("Built-in tools", chips(v.BuiltinTools, nil)))
	}
	if v.Folder != "" {
		objects = append(objects, infoRow("Folder", mono(v.Folder)))
	}
	return append(objects, changedRows(v.Changes)...)
}

func changedRows(changed []string) []fyne.CanvasObject {
	if len(changed) == 0 {
		return nil
	}
	var changes []fyne.CanvasObject
	for _, c := range changed {
		changes = append(changes, text(c))
	}
	return []fyne.CanvasObject{infoRow("Changed", changes...)}
}
