package ui

import (
	"cmp"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type fire struct {
	cli      cli.CLI
	win      fyne.Window
	async    Async
	name     string
	runnable func() *contract.HookView
	now      func() time.Time
	fired    func()

	dialog *modal
	fireB  *widget.Button
	dryB   *widget.Button
	sample string
	firing string
	result *contract.RunOutput
	err    string
}

func newFire(c cli.CLI, win fyne.Window, async Async, name string, runnable func() *contract.HookView, now func() time.Time, fired func()) *fire {
	return &fire{cli: c, win: win, async: async, name: name, runnable: runnable, now: now, fired: fired}
}

func (f *fire) actions() []contract.Action {
	if v := f.runnable(); v != nil {
		return v.Actions
	}
	return nil
}

func (f *fire) open() {
	f.dryB = widget.NewButton("Dry Run", func() { f.run("fire-dry-run") })
	f.fireB = widget.NewButton("Fire", func() { f.run("fire") })
	f.fireB.Importance = widget.HighImportance
	f.dialog = showModal(f.win, "Fire "+f.name+" with a sample event",
		[]fyne.CanvasObject{widget.NewButton("Close", func() { f.dialog.hide() }), f.dryB, f.fireB},
		func() { f.dialog = nil })
	f.draw()
}

func (f *fire) draw() {
	if f.dialog == nil {
		return
	}
	f.dialog.show(f.view())
	for b, action := range map[*widget.Button]string{f.dryB: "fire-dry-run", f.fireB: "fire"} {
		if cli.Can(f.actions(), action) && f.firing == "" {
			b.Enable()
		} else {
			b.Disable()
		}
	}
}

func (f *fire) run(action string) {
	f.firing, f.result, f.err = action, nil, ""
	event := f.sample
	f.draw()
	f.async(func() func() {
		var out contract.RunOutput
		err := f.cli.Await(&out, f.actions(), action, "--event-json", event)
		return func() {
			f.firing = ""
			if err != nil {
				f.err = err.Error()
			} else {
				f.result = &out
			}
			if action == "fire" {
				f.fired()
			}
			f.draw()
		}
	})
}

func (f *fire) view() fyne.CanvasObject {
	editor := widget.NewMultiLineEntry()
	editor.TextStyle = fyne.TextStyle{Monospace: true}
	editor.SetText(f.sample)
	editor.SetMinRowsVisible(5)
	editor.OnChanged = func(s string) { f.sample = s }
	dryRun := "A dry run intercepts its writes, and needs no trust."
	if v := f.runnable(); v != nil && v.Program != nil {
		dryRun = "A program hook needs trusting even for a dry run."
	}
	objects := []fyne.CanvasObject{
		secondary("One event as its stream would print it: an id, a type, and optionally at and data. It runs whatever its staleness and rate."),
		editor, secondary(dryRun)}
	if f.firing != "" {
		what := "Running…"
		if f.firing == "fire-dry-run" {
			what = "Dry run going…"
		}
		objects = append(objects, container.NewHBox(spinner(), quiet(what)))
	}
	switch {
	case f.err != "":
		objects = append(objects, errorRow(f.err))
	case f.result != nil:
		objects = append(objects, divider(), fireResult(*f.result, f.now()))
	}
	return container.NewVBox(objects...)
}

func fireResult(out contract.RunOutput, now time.Time) fyne.CanvasObject {
	tags := container.NewHBox(quiet("How it went"))
	box := container.NewVBox(tags)
	if r := out.AgentResult; r != nil {
		if r.Outcome != "" {
			tags.Add(tag(r.Outcome, ""))
		}
		if r.DryRun {
			tags.Add(tag("dry run", theme.ColorNamePrimary))
		}
		if t := cmp.Or(r.Text, r.Reason); t != "" {
			l := text(t)
			l.Selectable = true
			box.Add(withCopy(l, t))
		}
	}
	if out.Program != nil {
		box.Add(programRun(*out.Program, nil, now))
	}
	return box
}

func sampleEvent(on contract.On) string {
	return "{\n  \"id\": \"sample-1\",\n  \"type\": \"" + cmp.Or(on.Type, "example") + "\",\n  \"data\": {}\n}"
}

func onPhrase(on contract.On) string {
	switch {
	case on.Type == "":
		return "any event (from " + on.Stream + ")"
	case on.Label == "":
		return "a " + on.Type + " event (from " + on.Stream + ")"
	}
	return on.Label + " (from " + on.Stream + ")"
}

func onText(on contract.On) string { return "When " + onPhrase(on) }
