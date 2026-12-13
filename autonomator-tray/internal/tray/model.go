package tray

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type Light string

const (
	Green  Light = "green"
	Yellow Light = "yellow"
	Red    Light = "red"
	Grey   Light = "grey"
)

func Responding(s *contract.RunStatus, now time.Time) bool {
	return s != nil && s.ValidUntil != nil && !now.After(*s.ValidUntil)
}

func LightFor(s *contract.RunStatus, now time.Time) Light {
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

func Pulsing(s *contract.RunStatus, now time.Time) bool {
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

func FrameFor(s *contract.RunStatus, now time.Time, pulse bool) Frame {
	return Frame{Light: LightFor(s, now), Dim: pulse && Pulsing(s, now)}
}

type ActionKind string

const (
	None       ActionKind = ""
	ShowWindow ActionKind = "show-window"
	ShowRun    ActionKind = "show-run"
	OpenLink   ActionKind = "open-url"
	Quit       ActionKind = "quit"
)

type Action struct {
	Kind   ActionKind
	Window Window
	Run    string
	URL    string
}

func show(kind WindowKind) Action { return Action{Kind: ShowWindow, Window: Window{Kind: kind}} }

func Target(t contract.RunStatusTarget) Action {
	switch t.Action {
	case "open-url":
		return Action{Kind: OpenLink, URL: t.URL}
	case "show-run":
		if t.Hook == "" {
			return Action{Kind: ShowRun, Run: t.Run}
		}
		return Action{Kind: ShowWindow, Window: Window{Kind: Named(t.Section), Name: t.Hook, Run: t.Run, Gaps: t.Gaps,
			Review: t.Run == "" && !t.Gaps}}
	case "show-stream":
		return Action{Kind: ShowWindow, Window: Window{Kind: StreamWindow, Name: t.Stream}}
	case "show-updates":
		return show(UpdatesWindow)
	case "show-setup":
		return show(SetupWindow)
	case "show-notifications":
		return show(NotificationsWindow)
	case "show-remotes":
		return show(SettingsWindow)
	}
	return show(RoutinesWindow)
}

func Named(section string) WindowKind {
	if section == "hooks" {
		return HookWindow
	}
	return RoutineWindow
}

func Listed(section string) WindowKind {
	if section == "hooks" {
		return HooksWindow
	}
	return RoutinesWindow
}

type MenuItem struct {
	Text      string
	Separator bool
	Health    string
	Running   bool
	Dim       bool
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

func Menu(name, version string, s *contract.RunStatus, now time.Time, pulse bool, update MenuItem, remote []contract.HookView) []MenuItem {
	items := []MenuItem{{Text: widened(name + " " + version)}}
	items = append(items, statusItems(s, now)...)
	items = append(items, separator(), update, separator(), routinesItem(s, remote, pulse))
	if hooks := hooksItem(s, remote, pulse); hooks != nil {
		items = append(items, *hooks)
	}
	notifications := "Notifications"
	if s != nil && s.PendingAcknowledgements > 0 {
		notifications += " (" + strconv.Itoa(s.PendingAcknowledgements) + ")"
	}
	items = append(items, MenuItem{Text: notifications, Action: show(NotificationsWindow)})
	return append(items,
		MenuItem{Text: "Settings", Action: show(SettingsWindow)},
		separator(),
		MenuItem{Text: "Quit", Action: Action{Kind: Quit}},
	)
}

func statusItems(s *contract.RunStatus, now time.Time) []MenuItem {
	if !Responding(s, now) {
		return []MenuItem{{Text: "Not responding"}}
	}
	if len(s.Reasons) == 0 {
		return []MenuItem{{Text: shorten(s.Summary)}}
	}
	var items []MenuItem
	for _, r := range s.Reasons {
		items = append(items, MenuItem{Text: shorten(r.Text), Health: r.Health, Action: Target(r.RunStatusTarget)})
	}
	return items
}

func routinesItem(s *contract.RunStatus, remote []contract.HookView, pulse bool) MenuItem {
	all := show(RoutinesWindow)
	sub := []MenuItem{{Text: "All Routines…", Action: all}, separator()}
	mine, theirs := sectionRows(s, remote, "routines", pulse)
	switch {
	case s == nil:
		sub = append(sub, MenuItem{Text: "Not responding"})
	case len(mine)+len(theirs) == 0:
		sub = append(sub, MenuItem{Text: "No routines"})
	}
	return MenuItem{Text: "Routines", Submenu: append(sub, bounded(mine, theirs, all)...)}
}

func hooksItem(s *contract.RunStatus, remote []contract.HookView, pulse bool) *MenuItem {
	mine, theirs := sectionRows(s, remote, "hooks", pulse)
	if s == nil || len(mine)+len(theirs) == 0 {
		return nil
	}
	all := show(HooksWindow)
	sub := []MenuItem{{Text: "All Hooks…", Action: all}, separator()}
	return &MenuItem{Text: "Hooks", Submenu: append(sub, bounded(mine, theirs, all)...)}
}

func sectionRows(s *contract.RunStatus, remote []contract.HookView, section string, pulse bool) (mine, theirs []MenuItem) {
	if s != nil {
		for _, r := range s.Entries {
			if Listed(r.Section) == Listed(section) {
				mine = append(mine, rowItem(r, pulse))
			}
		}
	}
	for _, r := range remote {
		if Listed(r.Section) == Listed(section) {
			theirs = append(theirs, rowItem(r.RunStatusEntry, pulse))
		}
	}
	return mine, theirs
}

func rowItem(r contract.RunStatusEntry, pulse bool) MenuItem {
	text := r.Name
	if r.Summary != "" {
		text += " — " + r.Summary
	}
	return MenuItem{Text: shorten(text), Health: healthOrNone(r.Health), Running: r.Running, Dim: r.Running && pulse,
		Action: Action{Kind: ShowWindow, Window: Window{Kind: Named(r.Section), Name: r.Name, Review: true}}}
}

const MenuRows = 10

func bounded(mine, theirs []MenuItem, all Action) []MenuItem {
	rows := append(slices.Clip(mine), theirs...)
	order := make([]int, len(rows))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(rank(rows[a]), rank(rows[b])) })
	kept := make([]bool, len(rows))
	for _, i := range order[:min(len(order), MenuRows)] {
		kept[i] = true
	}
	var mineKept, theirsKept []MenuItem
	for i, r := range rows {
		switch {
		case !kept[i]:
		case i < len(mine):
			mineKept = append(mineKept, r)
		default:
			theirsKept = append(theirsKept, r)
		}
	}
	out := divided(mineKept, theirsKept)
	if more := len(rows) - MenuRows; more > 0 {
		out = append(out, separator(), MenuItem{Text: "And " + strconv.Itoa(more) + " more…", Action: all})
	}
	return out
}

func rank(row MenuItem) int {
	switch {
	case row.Running:
		return 0
	case row.Health == "error" || row.Health == "attention":
		return 1
	}
	return 2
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

func ReopenWindow(s *contract.RunStatus) Window {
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
