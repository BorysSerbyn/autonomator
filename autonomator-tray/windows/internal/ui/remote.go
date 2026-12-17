package ui

import (
	"reflect"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

type section[T any] struct {
	remote string
	rows   []T
}

func sections[T any](rows []T, remoteOf func(T) string) []section[T] {
	out := []section[T]{{}}
	index := map[string]int{"": 0}
	for _, row := range rows {
		remote := remoteOf(row)
		i, ok := index[remote]
		if !ok {
			i = len(out)
			index[remote] = i
			out = append(out, section[T]{remote: remote})
		}
		out[i].rows = append(out[i].rows, row)
	}
	return out
}

func grouped[T any](rows []T, remoteOf func(T) string, s *contract.RunStatus, empty string,
	row func(T) fyne.CanvasObject, gap func() fyne.CanvasObject) []fyne.CanvasObject {
	all := sections(rows, remoteOf)
	out := []fyne.CanvasObject{rowsCard(all[0].rows, empty, row, gap)}
	for _, sec := range all[1:] {
		out = append(out, remoteHeader(s, sec.remote), rowsCard(sec.rows, "", row, gap))
	}
	return out
}

func rowsCard[T any](rows []T, empty string, row func(T) fyne.CanvasObject, gap func() fyne.CanvasObject) fyne.CanvasObject {
	if len(rows) == 0 {
		return card(false, padded(24, 24, 0, 0, container.NewCenter(quiet(empty))))
	}
	var objects []fyne.CanvasObject
	for i, r := range rows {
		if i > 0 {
			objects = append(objects, gap())
		}
		objects = append(objects, row(r))
	}
	return card(false, objects...)
}

func remoteHeader(s *contract.RunStatus, remote string) fyne.CanvasObject {
	header := container.NewVBox(heading(remote, false))
	if r := cli.RemoteEntry(s, remote); r != nil && r.Text != "" {
		header.Add(quiet(r.Text))
	}
	return padded(8, 0, 0, 0, header)
}

func remoteNote(remote string) fyne.CanvasObject {
	return quiet("Done on " + remote)
}

func offer(b *widget.Button, ok bool) *widget.Button {
	if !ok {
		b.Disable()
	}
	return b
}

func editTabs(can func(string) bool) []string {
	if can("edit") {
		return nil
	}
	return []string{MemoriesTab, SettingsTab}
}

func buttonRow(buttons []*widget.Button, busy bool) fyne.CanvasObject {
	row := container.NewHBox()
	for _, b := range buttons {
		if busy {
			b.Disable()
		}
		row.Add(b)
	}
	return row
}

func toggle(t *turnOn, can func(string) bool, p *pendingAction, paused func(bool)) *widget.Button {
	if b := t.button(); b != nil {
		return b
	}
	if can("resume") {
		return widget.NewButtonWithIcon(p.title("Resume", "resume"), theme.MediaPlayIcon(), func() { paused(false) })
	}
	return offer(widget.NewButtonWithIcon(p.title("Pause", "pause"), theme.MediaPauseIcon(), func() { paused(true) }), can("pause"))
}

func entries(s *contract.RunStatus) []contract.RunStatusEntry {
	if s == nil {
		return nil
	}
	return s.Entries
}

func entryChanged(a, b *contract.RunStatus, name string) bool {
	find := func(s *contract.RunStatus) *contract.RunStatusEntry {
		for _, e := range entries(s) {
			if e.Name == name {
				return &e
			}
		}
		return nil
	}
	return !reflect.DeepEqual(find(a), find(b))
}

func shownChanged(was, is *contract.RunStatus, now time.Time) bool {
	if was == nil || is == nil || tray.Responding(was, now) != tray.Responding(is, now) {
		return was != is
	}
	a, b := *was, *is
	a.ValidUntil, b.ValidUntil = nil, nil
	return !reflect.DeepEqual(a, b)
}
