package main

import (
	"context"
	"encoding/json"
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/appwindow"
)

func main() {
	appwindow.Main(map[string]appwindow.Page{"today": today, "about": about})
}

func today(whileShown context.Context, core appwindow.Core) fyne.CanvasObject {
	count := widget.NewLabel("Counting your automations…")
	core.Follow(whileShown, func(line []byte, err error) {
		var automations []struct{}
		if err != nil {
			count.SetText(err.Error())
		} else if json.Unmarshal(line, &automations) == nil {
			count.SetText(fmt.Sprintf("%d automations", len(automations)))
		}
	}, "automations", "list", "--watch")
	return container.NewPadded(container.NewVBox(widget.NewLabel("Today"), count))
}

func about(whileShown context.Context, core appwindow.Core) fyne.CanvasObject {
	version := widget.NewLabel("")
	go func() {
		said, err := core.Ask("version")
		if err != nil {
			said = []byte(err.Error())
		}
		fyne.Do(func() { version.SetText(string(said)) })
	}()
	return container.NewPadded(version)
}
