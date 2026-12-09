package tray

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
)

type Light string

const (
	Green  Light = "green"
	Yellow Light = "yellow"
	Red    Light = "red"
	Grey   Light = "grey"
)

func Responding(s *cli.RunStatus, now time.Time) bool {
	return s != nil && s.ValidUntil != nil && !now.After(*s.ValidUntil)
}

func LightFor(s *cli.RunStatus, now time.Time) Light {
	if !Responding(s, now) {
		return Red
	}
	switch s.Health {
	case "ok":
		return Green
	case "attention":
		return Yellow
	case "none":
		return Grey
	}
	return Red
}

func Pulsing(s *cli.RunStatus, now time.Time) bool {
	return Responding(s, now) && s.Busy
}

type Frame struct {
	Light Light
	Dim   bool
}

func (f Frame) File() string {
	if f.Dim {
		return "status-" + string(f.Light) + "-dim.png"
	}
	return "status-" + string(f.Light) + ".png"
}

func Frames() []Frame {
	var out []Frame
	for _, l := range []Light{Green, Yellow, Red, Grey} {
		out = append(out, Frame{Light: l}, Frame{Light: l, Dim: true})
	}
	return out
}

var PulseInterval = 800 * time.Millisecond

const DimAlpha = 0.25

func FrameFor(s *cli.RunStatus, now time.Time, pulse bool) Frame {
	return Frame{Light: LightFor(s, now), Dim: pulse && Pulsing(s, now)}
}

type ActionKind string

const (
	None       ActionKind = ""
	ShowWindow ActionKind = "show-window"
	Quit       ActionKind = "quit"
)

type Action struct {
	Kind   ActionKind
	Window Window
}

type MenuItem struct {
	Text      string
	Separator bool
	Health    string
	Action    Action
	Submenu   []MenuItem
}

func separator() MenuItem { return MenuItem{Separator: true} }

const MenuText = 80

const MenuWidth = 34

func widened(text string) string {
	if n := MenuWidth - utf8.RuneCountInString(text); n > 0 {
		return text + strings.Repeat("\u2007", n)
	}
	return text
}

func Menu(name, version string, s *cli.RunStatus, now time.Time, update MenuItem, remote Remote) []MenuItem {
	items := []MenuItem{{Text: widened(name + " " + version)}}
	items = append(items, statusItems(s, now)...)
	items = append(items, separator(), update, separator(), routinesItem(s, remote.Routines))
	if s != nil && len(s.Hooks)+len(remote.Hooks) > 0 {
		items = append(items, hooksItem(s, remote.Hooks))
	}
	notifications := "Notifications"
	if s != nil && len(s.Waiting) > 0 {
		notifications += " (" + strconv.Itoa(len(s.Waiting)) + ")"
	}
	items = append(items, MenuItem{Text: notifications, Action: Action{Kind: ShowWindow, Window: Window{Kind: NotificationsWindow}}})
	return append(items,
		MenuItem{Text: "Settings", Action: Action{Kind: ShowWindow, Window: Window{Kind: SettingsWindow}}},
		separator(),
		MenuItem{Text: "Quit", Action: Action{Kind: Quit}},
	)
}

func statusItems(s *cli.RunStatus, now time.Time) []MenuItem {
	if !Responding(s, now) {
		return []MenuItem{{Text: "Not responding"}}
	}
	if len(s.Reasons) == 0 {
		return []MenuItem{{Text: shorten(s.Summary)}}
	}
	var items []MenuItem
	for _, r := range s.Reasons {
		item := MenuItem{Text: shorten(r.Text)}
		switch {
		case r.Setup:
			item.Action = Action{Kind: ShowWindow, Window: Window{Kind: SetupWindow}}
		case r.Acknowledge:
			item.Action = Action{Kind: ShowWindow, Window: Window{Kind: NotificationsWindow}}
		case r.Watcher != "":
			item.Action = Action{Kind: ShowWindow, Window: Window{Kind: WatcherWindow, Routine: r.Watcher}}
		case (r.Gaps || r.Run != "") && r.Routine != "":
			kind := RoutineWindow
			if r.Hook {
				kind = HookWindow
			}
			item.Action = Action{Kind: ShowWindow, Window: Window{Kind: kind, Routine: r.Routine, Run: r.Run, Gaps: r.Gaps}}
		case r.Hook && r.Routine != "":
			item.Action = Action{Kind: ShowWindow, Window: Window{Kind: HookWindow, Routine: r.Routine, Review: true}}
		case r.Routine != "":
			item.Action = Action{Kind: ShowWindow, Window: Window{Kind: RoutineWindow, Routine: r.Routine, Review: true}}
		case r.Remote != "":
			item.Action = Action{Kind: ShowWindow, Window: Window{Kind: SettingsWindow}}
		}
		switch {
		case r.Failed:
			item.Health = "error"
		case r.Acknowledge, r.Gaps:
			item.Health = "attention"
		}
		items = append(items, item)
	}
	return items
}

type Remote struct {
	Routines []cli.RoutineInfo
	Hooks    []cli.HookInfo
}

func routinesItem(s *cli.RunStatus, remote []cli.RoutineInfo) MenuItem {
	sub := []MenuItem{
		{Text: "All Routines…", Action: Action{Kind: ShowWindow, Window: Window{Kind: RoutinesWindow}}},
		separator(),
	}
	switch {
	case s == nil:
		sub = append(sub, MenuItem{Text: "Not responding"})
	case len(s.Routines)+len(remote) == 0:
		sub = append(sub, MenuItem{Text: "No routines"})
	}
	var mine, theirs []MenuItem
	if s != nil {
		for _, r := range s.Routines {
			mine = append(mine, rowItem(r.Name, r.Summary, r.Health, RoutineWindow))
		}
	}
	for _, r := range remote {
		theirs = append(theirs, rowItem(r.Name, r.Summary, r.Health, RoutineWindow))
	}
	return MenuItem{Text: "Routines", Submenu: append(sub, divided(mine, theirs)...)}
}

func hooksItem(s *cli.RunStatus, remote []cli.HookInfo) MenuItem {
	sub := []MenuItem{
		{Text: "All Hooks…", Action: Action{Kind: ShowWindow, Window: Window{Kind: HooksWindow}}},
		separator(),
	}
	var mine, theirs []MenuItem
	for _, h := range s.Hooks {
		mine = append(mine, rowItem(h.Name, h.Summary, h.Health, HookWindow))
	}
	for _, h := range remote {
		theirs = append(theirs, rowItem(h.Name, h.Summary, h.Health, HookWindow))
	}
	return MenuItem{Text: "Hooks", Submenu: append(sub, divided(mine, theirs)...)}
}

func rowItem(name, summary, health string, kind WindowKind) MenuItem {
	text := name
	if summary != "" {
		text += " — " + summary
	}
	return MenuItem{Text: shorten(text), Health: healthOrNone(health),
		Action: Action{Kind: ShowWindow, Window: Window{Kind: kind, Routine: name, Review: true}}}
}

func divided(mine, theirs []MenuItem) []MenuItem {
	if len(mine) > 0 && len(theirs) > 0 {
		mine = append(mine, separator())
	}
	return append(mine, theirs...)
}

func healthOrNone(h string) string {
	if h == "ok" || h == "error" || h == "attention" {
		return h
	}
	return "none"
}

func shorten(s string) string {
	r := []rune(s)
	if len(r) <= MenuText {
		return s
	}
	return string(r[:MenuText-1]) + "…"
}

func ReopenWindow(s *cli.RunStatus) Window {
	if s != nil && len(s.SetupLeft) > 0 {
		return Window{Kind: SetupWindow}
	}
	return Window{Kind: SettingsWindow}
}

func SameShape(a, b []MenuItem) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.Separator != y.Separator || (x.Health == "") != (y.Health == "") ||
			(x.Action.Kind == None) != (y.Action.Kind == None) || !SameShape(x.Submenu, y.Submenu) {
			return false
		}
	}
	return true
}
