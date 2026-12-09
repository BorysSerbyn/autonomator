package ui

import (
	"reflect"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
)

type section[T any] struct {
	remote, state string
	rows          []T
}

func sections[T any](rows []T, origin func(T) (remote, state string)) []section[T] {
	out := []section[T]{{}}
	index := map[string]int{"": 0}
	for _, row := range rows {
		remote, state := origin(row)
		i, ok := index[remote]
		if !ok {
			i = len(out)
			index[remote] = i
			out = append(out, section[T]{remote: remote, state: state})
		}
		out[i].rows = append(out[i].rows, row)
	}
	return out
}

func grouped[T any](rows []T, origin func(T) (string, string), s *cli.RunStatus, now time.Time, empty string,
	row func(T) fyne.CanvasObject, gap func() fyne.CanvasObject) []fyne.CanvasObject {
	all := sections(rows, origin)
	out := []fyne.CanvasObject{rowsCard(all[0].rows, empty, row, gap)}
	for _, sec := range all[1:] {
		out = append(out, remoteHeader(s, sec.remote, sec.state, now), rowsCard(sec.rows, "", row, gap))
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

func remoteHeader(s *cli.RunStatus, remote, state string, now time.Time) fyne.CanvasObject {
	words := []string{remote}
	if state != "" {
		words = append(words, state)
	}
	if r := s.Remote(remote); r != nil && r.LastSeen != nil {
		words = append(words, "last seen "+when(*r.LastSeen, now))
	}
	return padded(8, 0, 0, 0, heading(strings.Join(words, " · "), false))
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

func standing(e *cli.RoutineStatus, health, summary string, running bool) (string, string, bool) {
	if e != nil {
		return e.Health, e.Summary, e.Running
	}
	return health, summary, running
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

// toggle is Turn On (titled turnOn's way: with an ellipsis when a review
// follows), Resume or Pause, as the core offers.
func toggle(can func(string) bool, p *pendingAction, title string, turnOn func(), paused func(bool)) *widget.Button {
	switch {
	case can("turn-on"):
		on := widget.NewButtonWithIcon(title, theme.ConfirmIcon(), turnOn)
		on.Importance = widget.HighImportance
		return on
	case can("resume"):
		return widget.NewButtonWithIcon(p.title("Resume", "resume"), theme.MediaPlayIcon(), func() { paused(false) })
	}
	return offer(widget.NewButtonWithIcon(p.title("Pause", "pause"), theme.MediaPauseIcon(), func() { paused(true) }), can("pause"))
}

func rowsChanged(a, b *cli.RunStatus) bool {
	return !reflect.DeepEqual(a.RowsRevisions(), b.RowsRevisions())
}
