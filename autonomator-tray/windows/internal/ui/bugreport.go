package ui

import (
	"net/url"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type bugReporter struct {
	cli     cli.CLI
	win     fyne.Window
	async   Async
	section string
	nounOf  string
	name    string
	actions func() []contract.Action
	redraw  func()
	fail    func(string)
	openURL func(string) error

	exporting bool
	report    *reportDialog
}

func newBugReporter(c cli.CLI, win fyne.Window, async Async, section, name string, actions func() []contract.Action,
	redraw func(), fail func(string)) *bugReporter {
	return &bugReporter{cli: c, win: win, async: async, section: section, name: name, actions: actions, redraw: redraw, fail: fail, openURL: openURL}
}

func (b *bugReporter) view() fyne.CanvasObject {
	export := offer(widget.NewButton("Export Logs…", b.exportLogs), cli.Can(b.actions(), "logs"))
	if b.exporting {
		export.SetText("Exporting…")
		export.Disable()
	}
	report := offer(widget.NewButton("Report a Bug…", b.startReport), cli.Can(b.actions(), "report"))
	export.Importance, report.Importance = widget.LowImportance, widget.LowImportance
	return right(export, report)
}

func (b *bugReporter) exportLogs() {
	b.exporting = true
	b.redraw()
	b.async(func() func() {
		var out contract.LogsOutput
		err := b.cli.Act(&out, b.actions(), "logs")
		return func() {
			b.exporting = false
			if err != nil {
				b.fail(err.Error())
				return
			}
			b.fail("")
			b.showExported(out, b.openURL(folderURL(out.Path)))
			b.redraw()
		}
	})
}

func folderURL(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.Dir(path)}).String()
}

func (b *bugReporter) exportedView(out contract.LogsOutput, openErr error) fyne.CanvasObject {
	where := secondary("Saved in its folder, now open in your file manager:")
	box := container.NewVBox()
	if openErr != nil {
		where = secondary("Saved here:")
		box.Add(errorRow("Couldn't open its folder: " + openErr.Error()))
	}
	runs := "no runs"
	if len(out.Runs) > 0 {
		runs = "its latest " + plural(len(out.Runs), "run", "runs")
	}
	box.Add(where)
	box.Add(mono(out.Path))
	box.Add(secondary("It holds the " + b.noun() + "'s file, " + runs + " and the app's log lines about them. " +
		"Things that look like secrets are redacted, but the runs' text and tool results are kept: read it before sharing it."))
	return fixedWidth(460, box)
}

func (b *bugReporter) showExported(out contract.LogsOutput, openErr error) {
	dialog.NewCustom("Logs Exported", "Done", b.exportedView(out, openErr), b.win).Show()
}

func (b *bugReporter) startReport() {
	b.report = newReportDialog(b)
	b.report.d.Show()
}

type reportDialog struct {
	b      *bugReporter
	title  *widget.Entry
	what   *widget.Entry
	attach *widget.Check

	sending bool
	err     string
	result  *contract.ReportOutput

	body *fyne.Container
	d    *dialog.CustomDialog
}

func newReportDialog(b *bugReporter) *reportDialog {
	r := &reportDialog{b: b, title: widget.NewEntry(), what: widget.NewMultiLineEntry(), body: container.NewVBox()}
	r.title.SetPlaceHolder("What went wrong, in a line")
	r.what.SetPlaceHolder("What happened, and what you expected")
	r.what.Wrapping = fyne.TextWrapWord
	r.what.SetMinRowsVisible(5)
	r.attach = widget.NewCheck("Attach logs", func(bool) { r.render() })
	r.d = dialog.NewCustomWithoutButtons("Report a Bug in "+b.name, fixedWidth(460, r.body), b.win)
	r.d.SetOnClosed(func() {
		if b.report == r {
			b.report = nil
		}
	})
	r.render()
	return r
}

func (r *reportDialog) render() {
	if r.result != nil {
		r.body.Objects = r.doneView()
		done := widget.NewButton("Done", r.d.Hide)
		done.Importance = widget.HighImportance
		r.d.SetButtons([]fyne.CanvasObject{done})
		r.body.Refresh()
		return
	}
	objects := []fyne.CanvasObject{
		widget.NewLabel("Title"), r.title,
		widget.NewLabel("What happened"), r.what,
		r.attach,
		secondary("The issue is filed from your own GitHub account, and is public if the repository is."),
	}
	if r.attach.Checked {
		objects = append(objects, secondary("The logs may hold the "+r.b.noun()+"'s text and tool results (things that look like secrets are redacted): read them before attaching them."))
	}
	if r.err != "" {
		objects = append(objects, errorRow(r.err))
	}
	r.body.Objects = objects
	r.body.Refresh()
	cancel := widget.NewButton("Cancel", r.d.Hide)
	open := widget.NewButton("Open on GitHub", r.send)
	open.Importance = widget.HighImportance
	if r.sending {
		open.SetText("Opening…")
		open.Disable()
		r.title.Disable()
		r.what.Disable()
		r.attach.Disable()
	} else {
		r.title.Enable()
		r.what.Enable()
		r.attach.Enable()
	}
	r.d.SetButtons([]fyne.CanvasObject{cancel, open})
}

func (r *reportDialog) doneView() []fyne.CanvasObject {
	res := r.result
	var objects []fyne.CanvasObject
	if res.Opened {
		objects = append(objects, text("The issue is open in your browser: read it, then submit it."))
	} else {
		u, err := url.Parse(res.URL)
		objects = append(objects, text("Your browser didn't open: open the issue here, read it, then submit it."))
		if err == nil {
			objects = append(objects, widget.NewHyperlink("New issue on "+res.Repo, u))
		}
	}
	if res.Logs != nil {
		objects = append(objects, text("Drag "+filepath.Base(res.Logs.Path)+" onto the issue before submitting it: it's in the folder that opened."),
			mono(res.Logs.Path))
	}
	return objects
}

func (r *reportDialog) send() {
	r.sending, r.err = true, ""
	r.render()
	title, what, attach := r.title.Text, r.what.Text, r.attach.Checked
	r.b.async(func() func() {
		args := []string{"--title=" + title, "--description=" + what}
		if attach {
			args = append(args, "--include-logs")
		}
		var res contract.ReportOutput
		err := r.b.cli.Act(&res, r.b.actions(), "report", args...)
		return func() {
			r.sending = false
			switch {
			case err != nil:
				r.err = err.Error()
			case res.Opened && res.Logs == nil:
				r.d.Hide()
				return
			default:
				r.result = &res
			}
			r.render()
		}
	})
}

func (b *bugReporter) noun() string { return b.nounOf }

func (b *bugReporter) loadNoun() {
	if b.nounOf != "" {
		return
	}
	b.async(func() func() {
		paths, err := b.cli.Paths()
		return func() {
			if err != nil {
				return
			}
			for _, s := range paths.Sections {
				if s.Name == b.section {
					b.nounOf = s.Noun
				}
			}
			b.redraw()
		}
	})
}
