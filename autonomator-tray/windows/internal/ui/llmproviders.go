package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const unsetEffort = "unset"

type llmProviders struct {
	hook *Hook

	view    *fyne.Container
	is      contract.LLMProvidersView
	open    map[string]bool
	models  map[string][]string
	working bool
	problem string
}

func newLLMProviders(of *Hook) *llmProviders {
	return &llmProviders{hook: of, view: container.NewStack(), open: map[string]bool{}, models: map[string][]string{}}
}

func (l *llmProviders) show(is *contract.LLMProvidersView) {
	if is == nil {
		return
	}
	l.is = *is
	if !typing(l.hook.win) {
		l.draw()
	}
}

func (l *llmProviders) draw() {
	l.view.Objects = []fyne.CanvasObject{card(false, l.rows()...)}
	l.view.Refresh()
}

func (l *llmProviders) rows() []fyne.CanvasObject {
	var trailing []fyne.CanvasObject
	if l.is.CanReset {
		b := widget.NewButton("Reset", func() { l.hook.reset(l.is.Setting) })
		b.Importance = widget.LowImportance
		trailing = append(trailing, b)
	}
	title := lines(iconTitle(chipIcon, "Providers", trailing...), padded(0, 0, 37, rowInset, secondary(l.is.About)))
	rows := []fyne.CanvasObject{padded(2, 2, 0, 0, title)}
	if problem := l.hook.errors[l.is.Setting]; problem != "" {
		rows = append(rows, inset(errorRow(problem)))
	}
	for i := range l.is.List {
		rows = append(rows, divider(), l.row(i))
	}
	add := widget.NewButton("Add…", nil)
	add.OnTapped = func() {
		widget.ShowPopUpMenuAtRelativePosition(l.addMenu(), l.hook.win.Canvas(), fyne.NewPos(0, add.Size().Height), add)
	}
	last := container.NewHBox(add)
	if len(l.is.Others) == 0 {
		add.Disable()
		last.Add(secondaryLine("All those in Settings are listed."))
	}
	return append(rows, divider(), padded(8, 8, rowInset, rowInset, last))
}

func (l *llmProviders) addMenu() *fyne.Menu {
	var items []*fyne.MenuItem
	for _, o := range l.is.Others {
		label := o.Title
		if o.State != "" {
			label += " (" + o.State + ")"
		}
		items = append(items, fyne.NewMenuItem(label, func() { l.save(append(l.texts(), o.Name)) }))
	}
	return fyne.NewMenu("", items...)
}

func (l *llmProviders) texts() []string {
	texts := make([]string, len(l.is.List))
	for i, row := range l.is.List {
		texts[i] = row.Text
	}
	return texts
}

func (l *llmProviders) save(texts []string) { l.hook.set(l.is.Setting, strings.Join(texts, ", ")) }

func (l *llmProviders) change(i int, model, effort string) {
	text := l.is.List[i].Name
	if model != "" {
		text += " model=" + model
	}
	if effort != "" {
		text += " effort=" + effort
	}
	texts := l.texts()
	texts[i] = text
	l.save(texts)
}

func (l *llmProviders) row(i int) fyne.CanvasObject {
	is := l.is.List[i]
	title := widget.NewLabelWithStyle(is.Title, fyne.TextAlignLeading, fyne.TextStyle{Bold: is.RunsOn})
	about := container.NewHBox(quiet(strconv.Itoa(i+1)), title)
	if is.RunsOn {
		about.Add(healthDot(is.Health, false, 8))
		about.Add(padded(0, 0, -6, 0, widget.NewLabel(is.RunsOnText)))
	}
	if is.Skipped != "" {
		title.Importance = widget.LowImportance
		about.Add(tag(is.Skipped, ""))
	}
	uses := summaryText(is.Uses, false)
	line := newDisclosure(l.open[is.Name], false, func() {
		l.open[is.Name] = !l.open[is.Name]
		l.draw()
		l.readModels(is.Name)
	}, container.NewBorder(nil, nil, about, nil, uses))

	move := func(icon fyne.Resource, can bool, to func([]string) []string) fyne.CanvasObject {
		b := widget.NewButtonWithIcon("", icon, func() { l.save(to(l.texts())) })
		b.Importance = widget.LowImportance
		enableIf(b, can)
		return b
	}
	swap := func(j int) func([]string) []string {
		return func(texts []string) []string {
			texts[i], texts[j] = texts[j], texts[i]
			return texts
		}
	}
	buttons := container.NewHBox(
		move(upIcon, i > 0, swap(i-1)),
		move(downIcon, i < len(l.is.List)-1, swap(i+1)),
		move(theme.CancelIcon(), len(l.is.List) > 1, func(texts []string) []string { return slices.Delete(texts, i, i+1) }))

	rows := []fyne.CanvasObject{container.NewBorder(nil, nil, nil, padded(0, 0, 0, rowInset-8, buttons), line)}
	if said := l.said(is); len(said) > 0 {
		rows = append(rows, padded(-4, 4, 50, rowInset-8, container.New(&stackLayout{}, said...)))
	}
	if l.open[is.Name] {
		rows = append(rows, padded(0, 10, 58, 10, l.inside(i)))
	}
	return container.New(&stackLayout{}, rows...)
}

func (l *llmProviders) said(is contract.LLMProviderRow) []fyne.CanvasObject {
	if !is.RunsOn {
		var notes []fyne.CanvasObject
		for _, p := range slices.Concat(is.Problems, is.CantDo) {
			notes = append(notes, secondary(p.Text))
		}
		return notes
	}
	var said []fyne.CanvasObject
	for _, p := range is.Problems {
		said = append(said, container.NewBorder(nil, nil, nil, container.NewCenter(widget.NewButton("Open Settings", l.hook.openSettings)), errorRow(p.Text)))
	}
	for _, p := range is.CantDo {
		said = append(said, errorRow(p.Text))
	}
	return said
}

func (l *llmProviders) readModels(name string) {
	if l.models[name] != nil {
		return
	}
	l.hook.async(func() func() {
		list, err := l.hook.cli.ProvidersList()
		return func() {
			if err != nil {
				return
			}
			for _, p := range list {
				l.models[p.Name] = p.Models
			}
			if !typing(l.hook.win) {
				l.draw()
			}
		}
	})
}

func (l *llmProviders) inside(i int) fyne.CanvasObject {
	is := l.is.List[i]
	about := "When unset, its default."
	if is.Exactly != "" {
		about += " " + is.Model + " is " + is.Exactly + " now."
	}
	model := settingRow(l.hook.win, contract.ProviderSetting{
		SettingState: contract.SettingState{ValueText: is.Model, IsDefault: true},
		Label:        "Model", Help: about, Placeholder: cmp.Or(is.DefaultModel, "unset"), Choices: l.models[is.Name],
	}, "", false, func(v string) { l.change(i, strings.TrimSpace(v), is.Effort) }, nil)

	efforts := append([]string{unsetEffort}, is.Efforts...)
	if is.Effort != "" && !slices.Contains(efforts, is.Effort) {
		efforts = append(efforts, is.Effort)
	}
	_, choose := picker(efforts, cmp.Or(is.Effort, unsetEffort), func(v string) {
		if v == unsetEffort {
			v = ""
		}
		l.change(i, is.Model, v)
	})
	effort := controlRow(lines(widget.NewLabel("Effort"), secondary("How hard the model thinks. When unset, the model's own default.")), choose)
	return dividedCard([]fyne.CanvasObject{model, effort})
}

func (l *llmProviders) banner(wontRun string) fyne.CanvasObject {
	bg := canvas.NewRectangle(tint(theme.ColorNameWarning, 26))
	bg.StrokeColor = tint(theme.ColorNameWarning, 77)
	bg.StrokeWidth = 1
	bg.CornerRadius = 10
	title := heading(wontRun, false)
	body := lines(title)
	buttons := container.NewHBox()
	for _, p := range l.is.Problems {
		body.Add(secondary(p.Fix))
		for _, a := range p.Actions {
			if a.Setting == "" {
				b := widget.NewButton(a.Label, func() { l.take(a) })
				enableIf(b, !l.working)
				buttons.Add(container.NewCenter(b))
			}
		}
	}
	buttons.Add(container.NewCenter(widget.NewButton("Open Settings", l.hook.openSettings)))
	if l.problem != "" {
		body.Add(errorRow(l.problem))
	}
	mark := widget.NewIcon(theme.NewWarningThemedResource(theme.WarningIcon()))
	return container.NewStack(bg, padded(4, 4, 12, rowInset-8, container.NewBorder(nil, nil, leadingIcon(mark), container.NewCenter(buttons), body)))
}

func (l *llmProviders) take(a contract.Action) {
	l.working, l.problem = true, ""
	l.hook.refresh()
	l.hook.async(func() func() {
		err := l.hook.cli.Take(nil, a)
		return func() {
			l.working, l.problem = false, errText(err)
			l.hook.refresh()
		}
	})
}
