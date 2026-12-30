package nav

import (
	"slices"
	"strconv"
	"testing"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

func hook(n string) Destination   { return Destination{Kind: tray.AutomationWindow, Name: n} }
func stream(n string) Destination { return Destination{Kind: tray.StreamWindow, Name: n} }

func TestOpeningFromOutsideShowsItInItsSection(t *testing.T) {
	s := New(Destination{Kind: tray.SettingsWindow})
	s.Show(hook("standup"))
	if s.Section().Kind != tray.AutomationsWindow || !slices.Equal(s.Path(), []Destination{hook("standup")}) || !s.CanGoBack() {
		t.Fatalf("%+v", s)
	}
	s.Show(Of(tray.Window{Kind: tray.StreamWindow, Name: "cal"}))
	if s.Section().Kind != tray.AutomationsWindow || s.Shown() != stream("cal") {
		t.Fatalf("%+v", s)
	}
	s.Show(Destination{Kind: tray.AutomationWindow, Name: "open-meet"})
	if s.Section().Kind != tray.AutomationsWindow || s.Shown() != (Destination{Kind: tray.AutomationWindow, Name: "open-meet"}) {
		t.Fatalf("%+v", s)
	}
	for _, section := range Sections {
		s.Show(section)
		if s.Section() != section || len(s.Path()) > 0 || s.Shown() != section {
			t.Fatalf("%+v: %+v", section, s)
		}
	}
}

func TestBackGoesToWhatItWasOpenedFrom(t *testing.T) {
	s := New(Destination{Kind: tray.AutomationsWindow})
	s.Show(hook("standup"))
	if backTitle(s) != "Automations" {
		t.Fatal(backTitle(s))
	}
	s.Push(hook("digest"))
	if backTitle(s) != "standup" || len(s.Open()) != 3 {
		t.Fatal(backTitle(s), s.Open())
	}
	s.Back()
	s.Back()
	s.Back()
	if backTitle(s) != "" {
		t.Fatal(backTitle(s))
	}
	if s.Section().Kind != tray.AutomationsWindow || s.Shown() != (Destination{Kind: tray.AutomationsWindow}) {
		t.Fatalf("%+v", s)
	}
}

func TestOpeningFromInsideStaysInTheSection(t *testing.T) {
	s := New(Destination{Kind: tray.SetupWindow})
	s.Push(hook("standup"))
	if s.Section().Kind != tray.SetupWindow || s.Shown() != hook("standup") {
		t.Fatalf("%+v", s)
	}
	s.Show(hook("open-meet"))
	s.Push(stream("cal"))
	s.Push(hook("other"))
	if !slices.Equal(s.Path(), []Destination{hook("open-meet"), stream("cal"), hook("other")}) {
		t.Fatalf("%+v", s.Path())
	}
	s.Push(stream("cal"))
	if !slices.Equal(s.Path(), []Destination{hook("open-meet"), stream("cal")}) {
		t.Fatalf("%+v", s.Path())
	}
	s.Push(Destination{Kind: tray.SettingsWindow})
	if s.Section().Kind != tray.SettingsWindow || len(s.Path()) > 0 {
		t.Fatalf("%+v", s)
	}
}

func TestWhatsDeletedCloses(t *testing.T) {
	s := New(Destination{Kind: tray.AutomationsWindow})
	s.Show(hook("open-meet"))
	s.Push(stream("cal"))
	s.Removed(hook("open-meet"))
	if s.Section().Kind != tray.AutomationsWindow || len(s.Path()) > 0 {
		t.Fatalf("%+v", s)
	}
	s.Removed(hook("gone"))
	if s.Shown() != (Destination{Kind: tray.AutomationsWindow}) {
		t.Fatalf("%+v", s)
	}
}

func TestAWindowOpenedOnSomethingGoesBackToItsSection(t *testing.T) {
	s := Showing(stream("cal"))
	if s.Section().Kind != tray.AutomationsWindow || s.Shown() != stream("cal") || backTitle(s) != "Automations" {
		t.Fatalf("%+v", s)
	}
	s.Back()
	if s.Shown() != (Destination{Kind: tray.AutomationsWindow}) || s.CanGoBack() || !s.CanGoForward() {
		t.Fatalf("%+v", s)
	}
	if Showing(Destination{Kind: tray.SettingsWindow}).CanGoBack() {
		t.Fatal("Back on a window opened on Settings")
	}
}

func TestBackAndForwardGoThroughWhereItsBeen(t *testing.T) {
	s := New(Destination{Kind: tray.AutomationsWindow})
	s.Push(hook("standup"))
	s.Select(Destination{Kind: tray.NotificationsWindow})
	s.Push(hook("open-meet"))
	s.Push(stream("cal"))
	if backTitle(s) != "open-meet" || s.CanGoForward() {
		t.Fatalf("%+v", s)
	}
	var titles []string
	for s.CanGoBack() {
		titles = append(titles, backTitle(s))
		s.Back()
	}
	if !slices.Equal(titles, []string{"open-meet", "Notifications", "standup", "Automations"}) || s.Shown() != (Destination{Kind: tray.AutomationsWindow}) {
		t.Fatalf("%q %+v", titles, s)
	}
	s.Forward()
	s.Forward()
	if s.Section().Kind != tray.NotificationsWindow || s.Shown() != (Destination{Kind: tray.NotificationsWindow}) || !s.CanGoForward() {
		t.Fatalf("%+v", s)
	}
	s.Select(Destination{Kind: tray.SettingsWindow})
	if s.CanGoForward() || backTitle(s) != "Notifications" {
		t.Fatalf("%+v", s)
	}
	s.Forward()
	if s.Shown() != (Destination{Kind: tray.SettingsWindow}) {
		t.Fatalf("%+v", s)
	}
}

func backTitle(s State) string {
	if !s.CanGoBack() {
		return ""
	}
	s.Back()
	return s.Shown().Title()
}

func TestTheHistoryIsLimited(t *testing.T) {
	s := New(Destination{Kind: tray.AutomationsWindow})
	for i := range HistoryLimit + 10 {
		s.Push(hook(strconv.Itoa(i)))
	}
	n := 0
	for ; s.CanGoBack(); n++ {
		s.Back()
	}
	if n != HistoryLimit-1 {
		t.Fatalf("%d steps back", n)
	}
}
