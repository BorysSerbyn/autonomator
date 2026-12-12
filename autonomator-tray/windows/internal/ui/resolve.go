package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	resolveTitle   = "Resolve Missed Occurrences…"
	catchUpExplain = "Runs each one as it would have run when it was due, the oldest 20 at a time, one after another " +
		"in the background. One that fails stays missed; the rest go on."
	dismissExplain = "Counts them all as done without running them, for good. Their runs stay in Runs as they ended, " +
		"marked dismissed."
)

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

func gapCount(n int) string {
	if n >= 1000 {
		return "1000+ missed occurrences"
	}
	return plural(n, "missed occurrence", "missed occurrences")
}

func catchingUpText(c contract.RunStatusCatchingUp) string {
	s := "Caught up " + itoa(c.Done) + " of " + itoa(c.Done+c.Failed+c.Left)
	if c.Failed > 0 {
		s += " · " + itoa(c.Failed) + " failed"
	}
	return s + " · " + itoa(c.Left) + " to go"
}

type resolve struct {
	cli        cli.CLI
	win        fyne.Window
	async      Async
	name       string
	actions    func() []contract.Action
	resolved   func()
	whenLoaded bool
}

func newResolve(c cli.CLI, win fyne.Window, async Async, name string, actions func() []contract.Action, resolved func()) *resolve {
	return &resolve{cli: c, win: win, async: async, name: name, actions: actions, resolved: resolved}
}

func (r *resolve) can(action string) bool { return cli.Can(r.actions(), action) }

func (r *resolve) offered() bool { return r.can("catch-up") || r.can("dismiss") }

func (r *resolve) request(loaded bool) {
	if !loaded {
		r.whenLoaded = true
		return
	}
	if r.offered() {
		r.open()
	}
}

func (r *resolve) loaded() {
	if r.whenLoaded {
		r.whenLoaded = false
		r.request(true)
	}
}

func (r *resolve) button() *widget.Button {
	b := widget.NewButtonWithIcon(resolveTitle, theme.WarningIcon(), r.open)
	b.Importance = widget.WarningImportance
	return b
}

func (r *resolve) open() {
	explained := false
	body := container.NewVBox()
	var d *dialog.CustomDialog
	var render func()
	render = func() {
		body.Objects = []fyne.CanvasObject{
			text("They're why " + r.name + " is yellow. Catch them up, or dismiss them."),
			newDisclosure(explained, false, func() { explained = !explained; render() }, widget.NewLabel("What's the difference?")),
		}
		if explained {
			body.Add(padded(0, 4, rowInset-8, 0, container.NewVBox(
				lines(heading("Catch Up", false), secondary(catchUpExplain)),
				lines(heading("Dismiss", false), secondary(dismissExplain)))))
		}
		body.Refresh()
	}
	render()
	then := func(f func()) func() { return func() { d.Hide(); f() } }
	dismiss := offer(widget.NewButton("Dismiss…", then(r.dismiss)), r.can("dismiss"))
	catchUp := offer(widget.NewButton("Catch Up…", then(r.catchUp)), r.can("catch-up"))
	catchUp.Importance = widget.HighImportance
	d = dialog.NewCustomWithoutButtons("Resolve missed occurrences of "+r.name, fixedWidth(520, body), r.win)
	d.SetButtons([]fyne.CanvasObject{widget.NewButton("Cancel", d.Hide), dismiss, catchUp})
	d.Show()
}

func (r *resolve) catchUp() {
	r.step("Catch up "+r.name, catchUpExplain, "Catch Up", "catch-up", widget.HighImportance,
		func() ([]contract.RunStatusGap, int, error) {
			var plan contract.CatchUpOutput
			err := r.cli.Act(&plan, r.actions(), "catch-up", "--dry-run")
			return plan.Gaps, plan.Left, err
		},
		func() error { return r.cli.Act(nil, r.actions(), "catch-up") })
}

func (r *resolve) dismiss() {
	r.step("Dismiss missed occurrences of "+r.name, dismissExplain+" It can't be undone.", "Dismiss All", "dismiss", widget.DangerImportance,
		func() ([]contract.RunStatusGap, int, error) {
			d, err := r.cli.Routine(r.name)
			return d.GapList, 0, err
		},
		func() error { return r.cli.Act(nil, r.actions(), "dismiss", "--all") })
}

func (r *resolve) step(title, explain, verb, action string, importance widget.Importance, load func() ([]contract.RunStatusGap, int, error), run func() error) {
	body := container.NewVBox()
	d := dialog.NewCustomWithoutButtons(title, fixedWidth(520, body), r.win)
	confirm := widget.NewButton(verb, nil)
	confirm.Importance = importance
	confirm.Disable()
	show := func(objects ...fyne.CanvasObject) {
		body.Objects = append([]fyne.CanvasObject{secondary(explain)}, objects...)
		body.Refresh()
	}
	confirm.OnTapped = func() {
		confirm.Disable()
		r.async(func() func() {
			err := run()
			return func() {
				if err != nil {
					confirm.Enable()
					body.Add(errorRow(err.Error()))
					return
				}
				d.Hide()
				r.resolved()
			}
		})
	}
	d.SetButtons([]fyne.CanvasObject{widget.NewButton("Cancel", d.Hide), confirm})
	show(spinner())
	d.Show()
	r.async(func() func() {
		gaps, left, err := load()
		return func() {
			if err != nil {
				show(errorRow(err.Error()))
				return
			}
			objects := []fyne.CanvasObject{gapTable(gaps)}
			if left > 0 {
				more := text(plural(left, "more stays", "more stay") + " missed after these: catch up again once they're done.")
				more.Importance = widget.WarningImportance
				objects = append(objects, more)
			}
			show(objects...)
			if action == "catch-up" {
				confirm.SetText(verb + " " + itoa(len(gaps)))
			}
			if len(gaps) > 0 && r.can(action) {
				confirm.Enable()
			}
		}
	})
}

func gapWhen(g contract.RunStatusGap) string { return g.At.Local().Format("Mon 2 Jan, 15:04") }

func gapTable(gaps []contract.RunStatusGap) fyne.CanvasObject {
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

func gapOutcome(g contract.RunStatusGap) fyne.CanvasObject {
	if g.Outcome == "" {
		return tag("not run yet", "")
	}
	return outcomeTag(g.Outcome)
}

func (r *resolve) status(gaps int, catchingUp *contract.RunStatusCatchingUp) []fyne.CanvasObject {
	var objects []fyne.CanvasObject
	if r.offered() && gaps > 0 {
		note := widget.NewRichText(&widget.TextSegment{Text: "Yellow: " + gapCount(gaps) + " to catch up or dismiss.", Style: widget.RichTextStyle{
			ColorName: theme.ColorNameWarning, SizeName: theme.SizeNameCaptionText, Alignment: fyne.TextAlignTrailing}})
		note.Wrapping = fyne.TextWrapWord
		objects = append(objects, note)
	}
	if c := catchingUp; c != nil {
		bar := widget.NewProgressBar()
		if taken := c.Done + c.Failed + c.Left; taken > 0 {
			bar.SetValue(float64(c.Done+c.Failed) / float64(taken))
		}
		bar.TextFormatter = func() string { return "" }
		objects = append(objects, card(false, padded(6, 6, rowInset-8, rowInset-8, container.NewVBox(
			lines(heading("Catching up", false), secondary(catchingUpText(*c))), bar))))
	}
	return objects
}

func detailHeader(health string, running bool, title, controls fyne.CanvasObject, stacked bool) fyne.CanvasObject {
	dot := padded(0, 0, 0, 2, healthDot(health, running, 12))
	if stacked {
		return container.NewVBox(container.NewBorder(nil, nil, dot, nil, title), right(controls))
	}
	return container.NewBorder(nil, nil, dot, container.NewCenter(controls), title)
}

func eachRunRows(o contract.HookView) []fyne.CanvasObject {
	words, detail := eachRunWords(o.EachRun, o.CatchUpWindow)
	if words == "" {
		return nil
	}
	return []fyne.CanvasObject{infoRow("Each run", lines(widget.NewLabel(words), secondary(detail)))}
}

func occurrences(e *contract.RunStatusEntry, d *contract.HookView) (int, *contract.RunStatusCatchingUp) {
	if e != nil {
		return e.Gaps, e.CatchingUp
	}
	if d != nil {
		return d.Gaps, d.CatchingUp
	}
	return 0, nil
}
