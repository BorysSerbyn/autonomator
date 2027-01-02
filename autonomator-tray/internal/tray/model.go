package tray

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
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
	switch cli.Head(s).Status.Health {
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
	return Responding(s, now) && !cli.Head(s).Status.Idling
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
	OpenLink   ActionKind = "open-url"
	Quit       ActionKind = "quit"
)

type Action struct {
	Kind   ActionKind
	Window Window
	URL    string
}

func show(kind WindowKind) Action { return Action{Kind: ShowWindow, Window: Window{Kind: kind}} }

func showPage(id string) Action {
	return Action{Kind: ShowWindow, Window: Window{Kind: PageWindow, Name: id}}
}

func Target(t contract.RunStatusTarget) Action {
	switch t.Action {
	case "open-url":
		return Action{Kind: OpenLink, URL: t.URL}
	case "show-run":
		return Action{Kind: ShowWindow, Window: Window{Kind: AutomationWindow, Name: t.Hook, Run: t.Run, Gaps: t.Gaps,
			Review: t.Review}}
	case "show-stream":
		return Action{Kind: ShowWindow, Window: Window{Kind: StreamWindow, Name: t.Stream}}
	case "show-updates":
		return show(UpdatesWindow)
	case "show-setup":
		return show(SetupWindow)
	case "show-notifications":
		return show(NotificationsWindow)
	case "show-remotes":
		return Action{Kind: ShowWindow, Window: Window{Kind: SettingsWindow, Remotes: true}}
	case "show-page":
		return showPage(t.Page)
	}
	return show(AutomationsWindow)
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

func Menu(name, version string, s *contract.RunStatus, rows []contract.HookView, pages []contract.Page, now time.Time, pulse bool, update MenuItem) []MenuItem {
	items := []MenuItem{{Text: widened(name + " " + version)}}
	items = append(items, statusItems(s, now)...)
	items = append(items, separator(), update, separator())
	for _, p := range pages {
		if p.Menu {
			items = append(items, MenuItem{Text: p.Title, Action: showPage(p.ID)})
		}
	}
	items = append(items, automationsItem(rows, pulse), MenuItem{Text: "Notifications", Action: show(NotificationsWindow)})
	return append(items,
		MenuItem{Text: "Settings", Action: show(SettingsWindow)},
		separator(),
		MenuItem{Text: "Quit", Action: Action{Kind: Quit}},
	)
}

func Says(s *contract.RunStatus, now time.Time) (says []string) {
	if !Responding(s, now) {
		return []string{"Not responding"}
	}
	for _, r := range cli.Reaching(s) {
		says = append(says, r.Text)
	}
	if len(says) == 0 {
		return []string{cli.Head(s).Summary}
	}
	return says
}

func statusItems(s *contract.RunStatus, now time.Time) []MenuItem {
	if !Responding(s, now) || len(cli.Reaching(s)) == 0 {
		return []MenuItem{{Text: shorten(Says(s, now)[0])}}
	}
	var items []MenuItem
	for _, r := range cli.Reaching(s) {
		items = append(items, MenuItem{Text: shorten(r.Text), Health: r.Health, Action: Target(r.RunStatusTarget)})
	}
	return items
}

func automationsItem(rows []contract.HookView, pulse bool) MenuItem {
	all := show(AutomationsWindow)
	sub := []MenuItem{{Text: "All Automations…", Action: all}, separator()}
	switch {
	case rows == nil:
		return MenuItem{Text: "Automations", Submenu: append(sub, MenuItem{Text: "Not responding"})}
	case len(rows) == 0:
		return MenuItem{Text: "Automations", Submenu: append(sub, MenuItem{Text: "No automations"})}
	}
	for _, r := range rows[:min(len(rows), MenuRows)] {
		sub = append(sub, rowItem(r.RunStatusEntry, pulse))
	}
	if more := len(rows) - MenuRows; more > 0 {
		sub = append(sub, separator(), MenuItem{Text: "And " + strconv.Itoa(more) + " more…", Action: all})
	}
	return MenuItem{Text: "Automations", Submenu: sub}
}

func rowItem(r contract.RunStatusEntry, pulse bool) MenuItem {
	text := r.Name
	if r.Summary != "" {
		text += " — " + r.Summary
	}
	return MenuItem{Text: shorten(text), Health: healthOrNone(r.Health), Running: r.Running, Dim: r.Running && pulse,
		Action: Target(r.Target)}
}

const MenuRows = 10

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
