package ui

import (
	"context"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type Async func(work func() (apply func()))

func Background(work func() func()) {
	go func() {
		apply := work()
		fyne.Do(apply)
	}()
}

type Follow func(ctx context.Context, detail string, on func(*contract.RunStatus))

func Following(c cli.CLI) Follow {
	return func(ctx context.Context, detail string, on func(*contract.RunStatus)) {
		go c.Follow(ctx, detail, func(s *contract.RunStatus) {
			fyne.Do(func() {
				if ctx.Err() == nil {
					on(s)
				}
			})
		})
	}
}

func settingRow(win fyne.Window, s contract.SettingState, label, problem string, busy bool, set func(string), reset func()) fyne.CanvasObject {
	name := widget.NewLabel(label)
	tags := container.NewHBox(name)
	if s.NotImplemented {
		tags.Add(tag("Not implemented", theme.ColorNameWarning))
	}
	if s.Inactive != "" {
		name.Importance = widget.LowImportance
		tags.Add(tag(s.Inactive, ""))
	}
	words := lines(tags)
	if s.Description != "" {
		words.Add(secondary(s.Description))
	}
	if help := s.EnumHelp[s.ValueText]; help != "" {
		words.Add(secondary(help))
	}
	if problem != "" {
		words.Add(errorRow(problem))
	}

	controls := container.NewHBox()
	if !s.IsDefault {
		r := widget.NewButton("Reset", reset)
		r.Importance = widget.LowImportance
		if busy {
			r.Disable()
		}
		controls.Add(container.NewCenter(r))
	}
	for _, c := range control(win, s, label, busy || s.NotImplemented || s.Inactive != "", set) {
		controls.Add(container.NewCenter(c))
	}
	if s.Unit != "" {
		u := widget.NewLabel(s.Unit)
		u.Importance = widget.LowImportance
		controls.Add(container.NewCenter(u))
	}
	return padded(4, 4, rowInset-8, rowInset-8, container.NewBorder(nil, nil, nil, container.NewCenter(controls), words))
}

func control(win fyne.Window, s contract.SettingState, label string, disabled bool, set func(string)) []fyne.CanvasObject {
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
		sel.PlaceHolder = label
		off(sel)
		return []fyne.CanvasObject{sized}
	}
	field := newCommitEntry(s.ValueText, set)
	field.PlaceHolder = s.DefaultText
	if field.PlaceHolder == "" {
		field.PlaceHolder = "unset"
	}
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
