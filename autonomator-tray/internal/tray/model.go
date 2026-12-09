// Package tray is the tray's behaviour, as autonomator-ui's indicator,
// notifier and updates behave: what the icon and menu show for a run
// status, delivering the app's notifications, and updates. It shows what the
// core says and runs what the core offers, through its CLI only; the desktop
// (the tray icon, notifications, windows) is behind interfaces.
package tray

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
)

// Light is what the status dot shows.
type Light string

// The lights: the core's health as is (ok, attention, error, none), and
// red when it isn't responding.
const (
	Green  Light = "green"
	Yellow Light = "yellow"
	Red    Light = "red"
	Grey   Light = "grey"
)

// Responding is whether the core is responding: its status is readable and
// not past validUntil. The tray's only judgement; everything else it shows
// is the core's (health, reasons).
func Responding(s *cli.RunStatus, now time.Time) bool {
	return s != nil && s.ValidUntil != nil && !now.After(*s.ValidUntil)
}

// LightFor is the dot for a status: the core's verdict as is, and red when
// there's no readable status or it's past its validUntil.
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

// Pulsing is whether the dot pulses: the core says a routine is running,
// and its status is still valid (an expired status shows red, not activity).
func Pulsing(s *cli.RunStatus, now time.Time) bool {
	return Responding(s, now) && s.Busy
}

// Frame is one tray icon: the glyph with its dot in a light, dimmed for the
// second half of a pulse.
type Frame struct {
	Light Light
	Dim   bool
}

// File is the frame's icon in the tray's icons folder.
func (f Frame) File() string {
	if f.Dim {
		return "status-" + string(f.Light) + "-dim.png"
	}
	return "status-" + string(f.Light) + ".png"
}

// Frames are every icon the tray shows, made when the app is packaged.
func Frames() []Frame {
	var out []Frame
	for _, l := range []Light{Green, Yellow, Red, Grey} {
		out = append(out, Frame{Light: l}, Frame{Light: l, Dim: true})
	}
	return out
}

// PulseInterval is how long each half of a pulse lasts (autonomator-ui fades
// the dot over 0.8s and back).
var PulseInterval = 800 * time.Millisecond

// DimAlpha is a pulsing dot's opacity in its dim half (autonomator-ui fades
// it to 0.25).
const DimAlpha = 0.25

// FrameFor is the icon to show: pulse is which half of a pulse it is in
// (only used while pulsing).
func FrameFor(s *cli.RunStatus, now time.Time, pulse bool) Frame {
	return Frame{Light: LightFor(s, now), Dim: pulse && Pulsing(s, now)}
}

// ActionKind is what choosing a menu item does.
type ActionKind string

// What menu items do.
const (
	None ActionKind = ""
	// ShowWindow opens one of the app's windows (through the window seam).
	ShowWindow ActionKind = "show-window"
	Quit       ActionKind = "quit"
)

// Action is a menu item's action and what it's about.
type Action struct {
	Kind   ActionKind
	Window Window
}

// MenuItem is one row of the menu. A row with no action is shown disabled
// (text); a separator has neither text nor action.
type MenuItem struct {
	Text      string
	Separator bool
	// Health is a routine's own health (ok, error, none), shown as a dot;
	// a failed run's reason has error's (red), and the one about
	// notifications needing acknowledgement attention's (yellow).
	Health  string
	Action  Action
	Submenu []MenuItem
}

func separator() MenuItem { return MenuItem{Separator: true} }

// MenuText is the longest a row's text gets (autonomator-ui wraps at the
// menu's width, then ends in an ellipsis; a tray menu can't wrap).
const MenuText = 80

// MenuWidth is the fewest characters the version line takes: neither
// dbusmenu nor a Windows menu has a width, and both shrink to their rows,
// so it's padded to keep the menu about 240 points wide.
const MenuWidth = 34

// widened is text padded with figure spaces (which no desktop trims or
// collapses) to MenuWidth characters.
func widened(text string) string {
	if n := MenuWidth - utf8.RuneCountInString(text); n > 0 {
		return text + strings.Repeat("\u2007", n)
	}
	return text
}

// Menu is the tray's menu for a status, as autonomator-ui's: the version, the
// status in the core's words (while setup isn't done, its reason "Finish
// Setup (N to do)…", opening Setup), Manage Updates… (update: saying when
// one is available or installing), Routines › (each routine with its
// health and summary), Hooks › (each hook, while there are any),
// Notifications (with how many wait to be acknowledged: "Notifications
// (2)"), Settings, Quit.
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

// statusItems are what the status is, in the core's words: why it's red
// (one about a failed run with a red dot, opening its routine's or hook's
// window on that run; one about a routine or hook with no run, its window
// on its Turn On review; one about a watcher, its window), or its summary.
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
			// Setup's steps, turning on what isn't trusted among them.
			item.Action = Action{Kind: ShowWindow, Window: Window{Kind: SetupWindow}}
		case r.Acknowledge:
			// "Needs acknowledgement": Notifications, to acknowledge them.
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
			// Nothing ran (it isn't trusted, say): its window, on its review.
			item.Action = Action{Kind: ShowWindow, Window: Window{Kind: RoutineWindow, Routine: r.Routine, Review: true}}
		case r.Remote != "":
			item.Action = Action{Kind: ShowWindow, Window: Window{Kind: SettingsWindow}}
		}
		switch {
		case r.Failed:
			item.Health = "error"
		case r.Acknowledge, r.Gaps:
			// What makes the status yellow.
			item.Health = "attention"
		}
		items = append(items, item)
	}
	return items
}

// Remote is my remotes' routines and hooks (`routines list`, `hooks list`).
type Remote struct {
	Routines []cli.RoutineInfo
	Hooks    []cli.HookInfo
}

// routinesItem is Routines ›: All Routines…, then every routine with its
// health and summary as the core gives them, then, after a separator, my
// remotes' (named <remote>:<name>); choosing one opens it.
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

// hooksItem is Hooks ›: All Hooks…, then every hook with its health and
// summary as the core gives them, then my remotes' as Routines › has them;
// choosing one opens its window. Hooks aren't routines: they never show
// under Routines ›.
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

// rowItem is a routine or hook: its name and summary, with its health's
// dot, opening its window.
func rowItem(name, summary, health string, kind WindowKind) MenuItem {
	text := name
	if summary != "" {
		text += " — " + summary
	}
	return MenuItem{Text: shorten(text), Health: healthOrNone(health),
		Action: Action{Kind: ShowWindow, Window: Window{Kind: kind, Routine: name, Review: true}}}
}

// divided is mine, then theirs after a separator (when there are both).
func divided(mine, theirs []MenuItem) []MenuItem {
	if len(mine) > 0 && len(theirs) > 0 {
		mine = append(mine, separator())
	}
	return append(mine, theirs...)
}

// healthOrNone is a routine's dot: ok green, error red, anything else grey.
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

// ReopenWindow is the window opening the app shows while it runs: Setup
// while the core's status lists setup steps still to do, else Settings
// (autonomator-ui's rule too). An unreadable status lists none.
func ReopenWindow(s *cli.RunStatus) Window {
	if s != nil && len(s.SetupLeft) > 0 {
		return Window{Kind: SetupWindow}
	}
	return Window{Kind: SettingsWindow}
}

// SameShape is whether menus a and b differ only in their rows' text, dot
// colours and actions, so a shown menu can be changed in place: the same
// rows, separators and submenus, each with or without a dot and enabled or
// not alike. A desktop keeps the submenus it has loaded only while the menu
// is changed in place; rebuilt, KDE can show a submenu empty for a while.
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
