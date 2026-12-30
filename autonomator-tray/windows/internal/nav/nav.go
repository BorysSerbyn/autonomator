package nav

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

var Sections = []Destination{
	{Kind: tray.AutomationsWindow}, {Kind: tray.NotificationsWindow},
	{Kind: tray.SetupWindow}, {Kind: tray.SettingsWindow}, {Kind: tray.UpdatesWindow},
}

var Groups = [][]Destination{Sections[:2], Sections[2:]}

var titles = map[tray.WindowKind]string{
	tray.AutomationsWindow: "Automations", tray.NotificationsWindow: "Notifications",
	tray.SetupWindow: "Setup", tray.SettingsWindow: "Settings", tray.UpdatesWindow: "Updates",
	tray.TemplateUpdatesWindow: "Template Updates", tray.GraphWindow: "Graph",
}

func Title(section tray.WindowKind) string { return titles[section] }

type Destination struct {
	Kind tray.WindowKind
	Name string
}

func Of(w tray.Window) Destination { return Destination{Kind: w.Kind, Name: w.Name} }

func (d Destination) Home() Destination {
	switch d.Kind {
	case tray.AutomationWindow, tray.StreamWindow, tray.GraphWindow:
		return Destination{Kind: tray.AutomationsWindow}
	}
	return d
}

func (d Destination) Root() bool { return d.Home() == d }

func (d Destination) Title() string {
	if d.Name == "" {
		return Title(d.Kind)
	}
	return d.Name
}

type Place struct {
	Section Destination
	Path    []Destination
}

func (p Place) Shown() Destination {
	if len(p.Path) > 0 {
		return p.Path[len(p.Path)-1]
	}
	return p.Section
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

func New(section Destination) State { return State{history: []Place{{Section: section}}} }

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

func (s State) Section() Destination { return s.Place().Section }

func (s State) Path() []Destination { return slices.Clone(s.Place().Path) }

func (s State) Shown() Destination { return s.Place().Shown() }

func (s State) CanGoBack() bool { return s.at > 0 }

func (s State) CanGoForward() bool { return s.at < len(s.history)-1 }

func (s State) Open() []Destination {
	p := s.Place()
	return append([]Destination{p.Section}, p.Path...)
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
		s.Select(d)
		return
	}
	p := s.Place()
	if i := slices.Index(p.Path, d); i >= 0 {
		s.goTo(Place{Section: p.Section, Path: p.Path[: i+1 : i+1]})
		return
	}
	s.goTo(Place{Section: p.Section, Path: append(slices.Clip(p.Path), d)})
}

func (s *State) Select(section Destination) { s.goTo(Place{Section: section}) }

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

func (s *State) Listed(pages func(id string) bool) (changed bool) {
	var kept []Place
	at := 0
	for i, p := range s.history {
		if p.Section.Kind == tray.PageWindow && !pages(p.Section.Name) {
			changed = true
			p = Place{Section: Sections[0]}
		}
		if len(kept) == 0 || !kept[len(kept)-1].equal(p) {
			kept = append(kept, p)
		}
		if i == s.at {
			at = len(kept) - 1
		}
	}
	s.history, s.at = kept, at
	return changed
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
