package nav

import (
	"slices"
	"strconv"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

var Sections = []tray.WindowKind{
	tray.RoutinesWindow, tray.HooksWindow, tray.NotificationsWindow,
	tray.SetupWindow, tray.SettingsWindow, tray.UpdatesWindow,
}

var Groups = [][]tray.WindowKind{Sections[:3], Sections[3:]}

var titles = map[tray.WindowKind]string{
	tray.RoutinesWindow: "Routines", tray.HooksWindow: "Hooks", tray.NotificationsWindow: "Notifications",
	tray.SetupWindow: "Setup", tray.SettingsWindow: "Settings", tray.UpdatesWindow: "Updates",
	tray.TemplateUpdatesWindow: "Template Updates",
}

func Title(section tray.WindowKind) string { return titles[section] }

func Badge(section tray.WindowKind, s *cli.RunStatus) string {
	if s == nil {
		return ""
	}
	switch section {
	case tray.NotificationsWindow:
		if n := len(s.Waiting); n > 0 {
			return strconv.Itoa(n)
		}
	case tray.SetupWindow:
		if n := len(s.SetupLeft); n > 0 {
			return strconv.Itoa(n) + " to do"
		}
	}
	return ""
}

func UpdatesBadge(u *cli.UpdateStatus) string {
	switch {
	case u == nil:
		return ""
	case u.Installing:
		return "Updating"
	case u.UpdateAvailable:
		return "New"
	}
	return ""
}

type Destination struct {
	Kind tray.WindowKind
	Name string
}

func Of(w tray.Window) Destination { return Destination{Kind: w.Kind, Name: w.Routine} }

func (d Destination) Home() tray.WindowKind {
	switch d.Kind {
	case tray.RoutineWindow:
		return tray.RoutinesWindow
	case tray.HookWindow, tray.WatcherWindow:
		return tray.HooksWindow
	}
	return d.Kind
}

func (d Destination) Root() bool { return d.Name == "" && d.Home() == d.Kind }

func (d Destination) Title() string {
	if d.Root() {
		return Title(d.Kind)
	}
	return d.Name
}

type Place struct {
	Section tray.WindowKind
	Path    []Destination
}

func (p Place) Shown() Destination {
	if len(p.Path) > 0 {
		return p.Path[len(p.Path)-1]
	}
	return Destination{Kind: p.Section}
}

func (p Place) equal(o Place) bool { return p.Section == o.Section && slices.Equal(p.Path, o.Path) }

func (p Place) without(d Destination) Place {
	if i := slices.Index(p.Path, d); i >= 0 {
		return Place{Section: p.Section, Path: p.Path[:i:i]}
	}
	return p
}

const HistoryLimit = 50

type State struct {
	history []Place
	at      int
}

func New(section tray.WindowKind) State { return State{history: []Place{{Section: section}}} }

func Showing(d Destination) State {
	s := New(d.Home())
	s.Show(d)
	return s
}

func (s State) Place() Place {
	if len(s.history) == 0 {
		return Place{Section: Sections[0]}
	}
	return s.history[s.at]
}

func (s State) History() []Place { return slices.Clone(s.history) }

func (s State) Section() tray.WindowKind { return s.Place().Section }

func (s State) Path() []Destination { return slices.Clone(s.Place().Path) }

func (s State) Shown() Destination { return s.Place().Shown() }

func (s State) CanGoBack() bool { return s.at > 0 }

func (s State) CanGoForward() bool { return s.at < len(s.history)-1 }

func (s State) BackTitle() string {
	if !s.CanGoBack() {
		return ""
	}
	return s.history[s.at-1].Shown().Title()
}

func (s State) ForwardTitle() string {
	if !s.CanGoForward() {
		return ""
	}
	return s.history[s.at+1].Shown().Title()
}

func (s State) Open() []Destination {
	p := s.Place()
	return append([]Destination{{Kind: p.Section}}, p.Path...)
}

func (s *State) Show(d Destination) {
	p := Place{Section: d.Home()}
	if !d.Root() {
		p.Path = []Destination{d}
	}
	if p.equal(s.Place()) {
		return
	}
	if !d.Root() {
		s.goTo(Place{Section: d.Home()})
	}
	s.goTo(p)
}

func (s *State) Push(d Destination) {
	if d.Root() {
		s.Select(d.Kind)
		return
	}
	p := s.Place()
	if i := slices.Index(p.Path, d); i >= 0 {
		s.goTo(Place{Section: p.Section, Path: p.Path[: i+1 : i+1]})
		return
	}
	s.goTo(Place{Section: p.Section, Path: append(slices.Clip(p.Path), d)})
}

func (s *State) Select(section tray.WindowKind) { s.goTo(Place{Section: section}) }

func (s *State) Back() {
	if s.CanGoBack() {
		s.at--
	}
}

func (s *State) Forward() {
	if s.CanGoForward() {
		s.at++
	}
}

func (s *State) Removed(d Destination) {
	if len(s.history) == 0 {
		return
	}
	var kept []Place
	at := 0
	for i, p := range s.history {
		p = p.without(d)
		if len(kept) == 0 || !kept[len(kept)-1].equal(p) {
			kept = append(kept, p)
		}
		if i == s.at {
			at = len(kept) - 1
		}
	}
	s.history, s.at = kept, at
}

func (s *State) goTo(p Place) {
	if p.equal(s.Place()) {
		return
	}
	before := []Place{s.Place()}
	if len(s.history) > 0 {
		before = s.history[:s.at+1]
	}
	if len(before) >= HistoryLimit {
		before = before[len(before)-HistoryLimit+1:]
	}
	s.history = append(slices.Clone(before), p)
	s.at = len(s.history) - 1
}
