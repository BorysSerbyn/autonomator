package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/automator-tray/internal/cli"
)

// The words of resolving missed occurrences, as automator-ui has them.
const (
	resolveTitle   = "Resolve Missed Occurrences…"
	catchUpExplain = "Runs each one as it would have run when it was due, the oldest 20 at a time, one after another " +
		"in the background. One that fails stays missed; the rest go on."
	dismissExplain = "Counts them all as done without running them, for good. Their runs stay in Runs as they ended, " +
		"marked dismissed."
)

// eachRunWords is how its runs relate, in words (each-run): "" from a core
// that doesn't say.
func eachRunWords(eachRun, window string) (words, detail string) {
	switch eachRun {
	case "stands-alone":
		detail = "A run that doesn't succeed leaves its occurrence missed until it's caught up or dismissed"
		if window != "" {
			detail += " (for " + window + ")"
		}
		return "Each run stands on its own", detail + "."
	case "supersedes-previous":
		return "Each run replaces the last", "A run that works makes earlier ones that didn't irrelevant."
	}
	return "", ""
}

// gapCount is a number of gaps in words: "1 missed occurrence", "1000+
// missed occurrences" (the core keeps the latest 1000).
func gapCount(n int) string {
	if n >= 1000 {
		return "1000+ missed occurrences"
	}
	return plural(n, "missed occurrence", "missed occurrences")
}

// catchingUpText is a catch-up under way in words.
func catchingUpText(c cli.CatchingUp) string {
	taken := c.Done + c.Failed + c.Left
	s := "Caught up " + itoa(c.Done) + " of " + itoa(taken)
	if c.Failed > 0 {
		s += " · " + itoa(c.Failed) + " failed"
	}
	return s + " · " + itoa(c.Left) + " to go"
}

// resolve is Resolve Missed Occurrences…: one dialog with Catch Up and
// Dismiss, a short section explaining each, and each one's own list of
// what it takes and its confirm. Nothing can be picked: it's all of them
// (Catch Up: the oldest 20 the core takes). It mirrors automator-ui's
// Resolve and ResolveSheet; the core decides what's offered (`catch-up`,
// `dismiss`).
type resolve struct {
	cli   cli.CLI
	win   fyne.Window
	async Async
	name  string
	hook  bool
	can   func(string) bool
	// resolved reads the screen again once one was confirmed.
	resolved func()

	// step is "" (the choice), "catch-up" or "dismiss".
	step      string
	gaps      []cli.Gap
	plan      *cli.CatchUpOutput
	loading   bool
	loadError string
	working   bool
	err       string
	explained bool

	body *fyne.Container
	d    *dialog.CustomDialog
}

func newResolve(c cli.CLI, win fyne.Window, async Async, name string, hook bool, can func(string) bool, resolved func()) *resolve {
	return &resolve{cli: c, win: win, async: async, name: name, hook: hook, can: can, resolved: resolved}
}

// offered is whether there's anything to resolve: the core offers catching
// up or dismissing only while it has gaps.
func (r *resolve) offered() bool { return r.can("catch-up") || r.can("dismiss") }

// button is Resolve Missed Occurrences…, yellow as what it resolves.
func (r *resolve) button() *widget.Button {
	b := widget.NewButtonWithIcon(resolveTitle, theme.WarningIcon(), r.open)
	b.Importance = widget.WarningImportance
	return b
}

// open shows the dialog on its choice, its gaps read afresh.
func (r *resolve) open() {
	r.step, r.plan, r.gaps, r.err, r.loadError, r.explained = "", nil, nil, "", "", false
	r.body = container.NewVBox()
	r.d = dialog.NewCustomWithoutButtons("Resolve missed occurrences of "+r.name, fixedWidth(520, r.body), r.win)
	r.render()
	r.d.Show()
	r.loadGaps()
}

func (r *resolve) showing() bool { return r.d != nil && r.body != nil }

func (r *resolve) loadGaps() {
	r.loading = true
	r.async(func() func() {
		var gaps []cli.Gap
		var err error
		if r.hook {
			var d cli.HookDetail
			d, err = r.cli.Hook(r.name)
			gaps = d.GapList
		} else {
			var d cli.RoutineDetail
			d, err = r.cli.Routine(r.name)
			gaps = d.GapList
		}
		return func() {
			r.loading = false
			if err != nil {
				r.loadError = err.Error()
			} else {
				r.gaps, r.loadError = gaps, ""
			}
			r.render()
		}
	})
}

// choose goes to Catch Up's or Dismiss's own step; Catch Up's list is
// what the core would take (`catch-up --dry-run`).
func (r *resolve) choose(step string) {
	r.step, r.err = step, ""
	if step == "catch-up" {
		r.plan, r.loading = nil, true
		r.async(func() func() {
			plan, err := r.cli.CatchUp(r.name, r.hook, true)
			return func() {
				r.loading = false
				if err != nil {
					r.loadError = err.Error()
				} else {
					r.plan, r.loadError = &plan, ""
				}
				r.render()
			}
		})
	}
	r.render()
}

// confirm is the step's confirm: catch up (in the background) or dismiss
// them all; the dialog closes once the core took it, else says why.
func (r *resolve) confirm() {
	r.working, r.err = true, ""
	r.render()
	step := r.step
	r.async(func() func() {
		var err error
		if step == "catch-up" {
			_, err = r.cli.CatchUp(r.name, r.hook, false)
		} else {
			_, err = r.cli.DismissAll(r.name, r.hook)
		}
		return func() {
			r.working = false
			if err != nil {
				r.err = err.Error()
				r.render()
				return
			}
			r.d.Hide()
			r.resolved()
		}
	})
}

func (r *resolve) render() {
	if !r.showing() {
		return
	}
	var objects []fyne.CanvasObject
	var buttons []fyne.CanvasObject
	cancel := widget.NewButton("Cancel", r.d.Hide)
	back := widget.NewButtonWithIcon("Back", theme.NavigateBackIcon(), func() { r.step, r.err = "", ""; r.render() })
	switch r.step {
	case "catch-up":
		objects = r.catchUpView()
		go1 := widget.NewButton("Catch Up", r.confirm)
		if r.plan != nil {
			go1.SetText("Catch Up " + itoa(len(r.plan.Gaps)))
		}
		go1.Importance = widget.HighImportance
		if r.plan == nil || len(r.plan.Gaps) == 0 || r.working || !r.can("catch-up") {
			go1.Disable()
		}
		buttons = []fyne.CanvasObject{back, cancel, go1}
	case "dismiss":
		objects = r.dismissView()
		all := widget.NewButton("Dismiss All", r.confirm)
		all.Importance = widget.DangerImportance
		if len(r.gaps) == 0 || r.working || !r.can("dismiss") {
			all.Disable()
		}
		buttons = []fyne.CanvasObject{back, cancel, all}
	default:
		objects = r.choiceView()
		dismiss := offer(widget.NewButton("Dismiss…", func() { r.choose("dismiss") }), r.can("dismiss"))
		catchUp := offer(widget.NewButton("Catch Up…", func() { r.choose("catch-up") }), r.can("catch-up"))
		catchUp.Importance = widget.HighImportance
		buttons = []fyne.CanvasObject{cancel, dismiss, catchUp}
	}
	if r.loadError != "" {
		objects = append(objects, errorRow(r.loadError))
	}
	if r.err != "" {
		objects = append(objects, errorRow(r.err))
	}
	if r.working {
		objects = append(objects, container.NewHBox(spinner(), quiet("Asking the core…")))
	}
	r.body.Objects = objects
	r.body.Refresh()
	r.d.SetButtons(buttons)
}

// choiceView is the choice: what's missed, and what each choice does,
// folded under "What's the difference?".
func (r *resolve) choiceView() []fyne.CanvasObject {
	var lead string
	switch {
	case r.loading && r.gaps == nil:
		lead = "Reading what was missed…"
	case len(r.gaps) == 0:
		lead = "Nothing is missed any more."
	default:
		lead = gapCount(len(r.gaps)) + ", the oldest " + gapWhen(r.gaps[0]) + ": they're why " + r.name +
			" is yellow. Catch them up, or dismiss them."
	}
	objects := []fyne.CanvasObject{text(lead)}
	if !r.can("catch-up") && r.can("dismiss") {
		objects = append(objects, secondary("A catch-up is under way: it can be caught up again once it's done."))
	}
	objects = append(objects, newDisclosure(r.explained, false, func() {
		r.explained = !r.explained
		r.render()
	}, widget.NewLabel("What's the difference?")))
	if r.explained {
		objects = append(objects, padded(0, 4, rowInset-8, 0, container.NewVBox(
			lines(heading("Catch Up", false), secondary(catchUpExplain)),
			lines(heading("Dismiss", false), secondary(dismissExplain)))))
	}
	return objects
}

func (r *resolve) catchUpView() []fyne.CanvasObject {
	objects := []fyne.CanvasObject{lines(heading("Catch up "+r.name, true), secondary(catchUpExplain))}
	if r.plan == nil {
		if r.loadError == "" {
			objects = append(objects, container.NewHBox(spinner(), quiet("Reading what it would catch up…")))
		}
		return objects
	}
	objects = append(objects, gapTable(r.plan.Gaps))
	if r.plan.Left > 0 {
		left := text(plural(r.plan.Left, "more stays", "more stay") + " missed after these: catch up again once they're done.")
		left.Importance = widget.WarningImportance
		objects = append(objects, left)
	}
	return objects
}

func (r *resolve) dismissView() []fyne.CanvasObject {
	objects := []fyne.CanvasObject{lines(heading("Dismiss "+gapCount(len(r.gaps)), true), secondary(dismissExplain+
		" It can't be undone."))}
	if len(r.gaps) > 0 {
		objects = append(objects, gapTable(r.gaps))
	}
	return objects
}

// gapWhen is when a gap was due, with its weekday (they're about days).
func gapWhen(g cli.Gap) string { return g.At.Local().Format("Mon 2 Jan, 15:04") }

// gapTable is a small scrolling table of gaps: when each was due, its
// latest outcome and why. Nothing in it can be picked.
func gapTable(gaps []cli.Gap) fyne.CanvasObject {
	rows := container.NewVBox()
	for i, g := range gaps {
		if i > 0 {
			rows.Add(divider())
		}
		why := secondaryLine(g.Reason)
		why.Truncation = fyne.TextTruncateEllipsis
		rows.Add(container.NewBorder(nil, nil, container.NewHBox(fixedWidth(150, widget.NewLabel(gapWhen(g))), gapOutcome(g)), nil, why))
	}
	scroll := container.NewVScroll(rows)
	scroll.SetMinSize(fyne.NewSize(480, min(float32(len(gaps))*44, 200)))
	return card(true, scroll)
}

// catchingUpView is a catch-up under way, from run status: how far it got,
// and Stop.
func catchingUpView(c cli.CatchingUp, stop *widget.Button) fyne.CanvasObject {
	bar := widget.NewProgressBar()
	if taken := c.Done + c.Failed + c.Left; taken > 0 {
		bar.SetValue(float64(c.Done+c.Failed) / float64(taken))
	}
	bar.TextFormatter = func() string { return "" }
	line := container.NewBorder(nil, nil, nil, container.NewCenter(stop), lines(heading("Catching up", false), secondary(catchingUpText(c))))
	return card(false, padded(6, 6, rowInset-8, rowInset-8, container.NewVBox(line, bar)))
}

// note is the yellow line under a screen's header while it has missed
// occurrences: they're why it's yellow.
func (r *resolve) note(gaps int) fyne.CanvasObject {
	if !r.offered() || gaps == 0 {
		return nil
	}
	note := widget.NewRichText(&widget.TextSegment{Text: "Yellow: " + gapCount(gaps) + " to catch up or dismiss.", Style: widget.RichTextStyle{
		ColorName: theme.ColorNameWarning, SizeName: theme.SizeNameCaptionText, Alignment: fyne.TextAlignTrailing}})
	note.Wrapping = fyne.TextWrapWord
	return note
}

// eachRunRows are how its runs relate, in words, and (when they stand
// alone) how many occurrences are missed, for its Status card.
func eachRunRows(o cli.Occurrences, gaps int) []fyne.CanvasObject {
	words, detail := eachRunWords(o.EachRun, o.CatchUpWindow)
	if words == "" {
		return nil
	}
	rows := []fyne.CanvasObject{infoRow("Each run", lines(widget.NewLabel(words), secondary(detail)))}
	if gaps > 0 {
		missed := widget.NewLabel(gapCount(gaps) + ": why it's yellow")
		missed.Importance = widget.WarningImportance
		rows = append(rows, infoRow("Missed", missed))
	}
	return rows
}

// occurrencesNow are its gaps and its catch-up as run status has them
// (newest), else as its row does.
func occurrencesNow(e *cli.RoutineStatus, o cli.Occurrences) (int, *cli.CatchingUp) {
	if e != nil {
		return e.Gaps, e.CatchingUp
	}
	return o.Gaps, o.CatchingUp
}

// occurrencesChanged is whether its gaps, or whether a catch-up of it is
// under way, changed: what the core offers on it may have.
func occurrencesChanged(a, b cli.RoutineStatus) bool {
	return a.Gaps != b.Gaps || (a.CatchingUp == nil) != (b.CatchingUp == nil)
}

// gapOutcome is a gap's latest outcome, tinted; "not run yet" for a
// backfilled one with none.
func gapOutcome(g cli.Gap) fyne.CanvasObject {
	if g.Outcome == "" {
		return tag("not run yet", "")
	}
	return outcomeTag(g.Outcome)
}
