package ui

import (
	"cmp"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type Async func(work func() (apply func()))

func Background(work func() func()) {
	go func() {
		apply := work()
		fyne.Do(apply)
	}()
}

func asListed(s contract.SettingState, label string) contract.ProviderSetting {
	return contract.ProviderSetting{SettingState: s, Label: label, Help: s.Description, Placeholder: cmp.Or(s.DefaultText, "unset")}
}

func settingRow(win fyne.Window, s contract.ProviderSetting, problem string, busy bool, set func(string), reset func()) fyne.CanvasObject {
	tags := container.NewHBox(widget.NewLabel(s.Label))
	if s.NotImplemented {
		tags.Add(tag("Not implemented", theme.ColorNameWarning))
	}
	words := lines(tags)
	for _, about := range []string{s.Help, s.EnumHelp[s.ValueText]} {
		if about != "" {
			words.Add(secondary(about))
		}
	}
	if problem != "" {
		words.Add(errorRow(problem))
	}

	var controls []fyne.CanvasObject
	if !s.IsDefault && !s.Needed && reset != nil {
		r := widget.NewButton("Reset", reset)
		r.Importance = widget.LowImportance
		if busy {
			r.Disable()
		}
		controls = append(controls, r)
	}
	controls = append(controls, control(win, s, busy || s.NotImplemented, set)...)
	if s.Unit != "" {
		controls = append(controls, quiet(s.Unit))
	}
	return controlRow(words, controls...)
}

func controlRow(words fyne.CanvasObject, controls ...fyne.CanvasObject) fyne.CanvasObject {
	right := container.NewHBox()
	for _, c := range controls {
		right.Add(container.NewCenter(c))
	}
	return padded(4, 4, rowInset-8, rowInset-8, container.NewBorder(nil, nil, nil, container.NewCenter(right), words))
}

func control(win fyne.Window, s contract.ProviderSetting, disabled bool, set func(string)) []fyne.CanvasObject {
	off := func(d fyne.Disableable) {
		if disabled {
			d.Disable()
		}
	}
	switch s.Type {
	case "bool":
		c := widget.NewCheck("", nil)
		c.Checked = s.ValueText == "true"
		c.OnChanged = func(on bool) {
			if on {
				set("true")
			} else {
				set("false")
			}
		}
		off(c)
		return []fyne.CanvasObject{c}
	case "enum":
		sel, sized := picker(s.Enum, s.ValueText, set)
		sel.PlaceHolder = s.Label
		off(sel)
		return []fyne.CanvasObject{sized}
	}
	field := newCommitEntry(win, s.ValueText, s.Choices, set)
	field.PlaceHolder = s.Placeholder
	width := float32(200)
	switch s.Type {
	case "int", "number", "percent", "duration":
		width = 72
	case "cron":
		width = 140
	}
	off(field)
	objects := []fyne.CanvasObject{fixedWidth(width, field)}
	if s.Type == "path" {
		choose := widget.NewButton("Choose…", func() {
			dialog.ShowFolderOpen(func(dir fyne.ListableURI, err error) {
				if err == nil && dir != nil {
					set(dir.Path())
				}
			}, win)
		})
		off(choose)
		objects = append(objects, choose)
	}
	return objects
}
