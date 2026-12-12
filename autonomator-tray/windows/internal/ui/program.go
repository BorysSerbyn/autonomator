package ui

import (
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func dryRunNote(p contract.ProgramView) string {
	if p.Writes {
		return "Dry Run passes it --dry-run: it's told to change nothing. Like a real run, a dry run needs it trusted."
	}
	return "It doesn't write: Dry Run runs it as it is. Like a real run, a dry run needs it trusted."
}

func checksumLine(sum string) fyne.CanvasObject {
	short := sum
	if len(sum) > 12 {
		short = sum[:12] + "…"
	}
	cp := widget.NewButtonWithIcon("Copy", theme.ContentCopyIcon(), func() {
		fyne.CurrentApp().Clipboard().SetContent(sum)
	})
	cp.Importance = widget.LowImportance
	return container.NewHBox(secondaryLine("SHA-256 "+short), cp)
}

func mono(s string) *widget.Label {
	l := widget.NewLabelWithStyle(s, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	l.Wrapping = fyne.TextWrapBreak
	l.Selectable = true
	return l
}

func programRows(p contract.ProgramView, signIn fyne.CanvasObject) []fyne.CanvasObject {
	return executableRows(p, signIn, true)
}

func executableRows(p contract.ProgramView, signIn fyne.CanvasObject, writes bool) []fyne.CanvasObject {
	exeRows := []fyne.CanvasObject{mono(p.Executable)}
	if p.Checksum != "" {
		exeRows = append(exeRows, checksumLine(p.Checksum))
	}
	objects := []fyne.CanvasObject{padded(6, 0, 0, 0, infoRow("Executable", exeRows...))}
	if writes {
		w := "No: a dry run runs it as it is"
		if p.Writes {
			w = "Yes: a dry run passes it --dry-run"
		}
		objects = append(objects, infoRow("Writes", text(w)))
	}
	if len(p.Args) > 0 {
		objects = append(objects, infoRow("Arguments", mono(strings.Join(p.Args, " "))))
	}
	if len(p.Secrets) > 0 {
		var secrets []fyne.CanvasObject
		for _, s := range p.Secrets {
			state := tag("Stored", successColour)
			if !s.Stored {
				state = tag("Not stored", theme.ColorNameWarning)
			}
			name := widget.NewLabelWithStyle(s.Name, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
			secrets = append(secrets, container.NewHBox(name, quiet("as $"+s.Env), state))
		}
		if signIn != nil {
			secrets = append(secrets, signIn)
		}
		objects = append(objects, infoRow("Secrets", secrets...))
	}
	return objects
}

func needsSignIn(p *contract.ProgramView) bool {
	if p == nil {
		return false
	}
	for _, s := range p.Secrets {
		if !s.Stored {
			return true
		}
	}
	return false
}

const outputLines = 24

func programRun(p contract.ProgramExecution, finished *time.Time, now time.Time) fyne.CanvasObject {
	tags := container.NewHBox(tag("exit "+itoa(p.ExitCode), ""))
	if p.DryRun {
		tags.Add(tag("dry run", theme.ColorNamePrimary))
	}
	var at fyne.CanvasObject = container.NewHBox()
	if finished != nil {
		at = quiet("Finished " + when(*finished, now))
	}
	box := container.NewVBox(container.NewBorder(nil, nil, tags, at))
	if p.Output == "" {
		return container.NewVBox(box, quiet("It printed nothing."))
	}
	out := padded(4, 4, 6, 6, mono(p.Output))
	if strings.Count(p.Output, "\n") >= outputLines {
		scroll := container.NewVScroll(out)
		scroll.SetMinSize(fyne.NewSize(0, 320))
		out = scroll
	}
	box.Add(card(true, withCopy(out, p.Output)))
	if p.OutputTruncated {
		box.Add(secondary("It printed more than is kept: this is its start and its end, with what was left out marked between them."))
	}
	return box
}

func programFile(d contract.HookView, command string) fyne.CanvasObject {
	return descriptionFile(sourceFile{title: "Program file", description: d.Description, path: d.Path, folder: d.Folder,
		source: d.Source, update: command + " routines update"})
}

type sourceFile struct {
	title, description, path, folder, source, update string
}

func descriptionFile(f sourceFile) fyne.CanvasObject {
	objects := []fyne.CanvasObject{cardTitle(f.title), divider()}
	if f.description != "" {
		objects = append(objects, infoRow("Description", text(f.description)))
	}
	objects = append(objects, infoRow("File", mono(f.path)))
	if f.folder != "" {
		objects = append(objects, infoRow("Data folder", mono(f.folder),
			secondary("Where it works: kept between runs, and when it's deleted.")))
	}
	objects = append(objects,
		padded(4, 0, rowInset-8, rowInset-8, card(true, padded(4, 4, 6, 6, mono(f.source)))),
		padded(0, 8, rowInset-8, rowInset-8, rich("Read-only: the app's copy. Update it from a terminal (`"+f.update+"`).")))
	return card(false, objects...)
}
