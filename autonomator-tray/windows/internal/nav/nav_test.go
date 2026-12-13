package nav

import (
	"slices"
	"strconv"
	"testing"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

func routine(n string) Destination { return Destination{Kind: tray.RoutineWindow, Name: n} }
func stream(n string) Destination  { return Destination{Kind: tray.StreamWindow, Name: n} }

func TestOpeningFromOutsideShowsItInItsSection(t *testing.T) {
	s := New(tray.SettingsWindow)
	s.Show(routine("standup"))
	if s.Section() != tray.RoutinesWindow || !slices.Equal(s.Path(), []Destination{routine("standup")}) || !s.CanGoBack() {
		t.Fatalf("%+v", s)
	}
	s.Show(Of(tray.Window{Kind: tray.StreamWindow, Name: "cal"}))
	if s.Section() != tray.HooksWindow || s.Shown() != stream("cal") {
		t.Fatalf("%+v", s)
	}
	s.Show(Destination{Kind: tray.HookWindow, Name: "open-meet"})
	if s.Section() != tray.HooksWindow || s.Shown() != (Destination{Kind: tray.HookWindow, Name: "open-meet"}) {
		t.Fatalf("%+v", s)
	}
	for _, section := range Sections {
		s.Show(Destination{Kind: section})
		if s.Section() != section || len(s.Path()) > 0 || s.Shown() != (Destination{Kind: section}) {
			t.Fatalf("%s: %+v", section, s)
		}
	}
}

func TestBackGoesToWhatItWasOpenedFrom(t *testing.T) {
	s := New(tray.RoutinesWindow)
	s.Show(routine("standup"))
	if backTitle(s) != "Routines" {
		t.Fatal(backTitle(s))
	}
	s.Push(routine("digest"))
	if backTitle(s) != "standup" || len(s.Open()) != 3 {
		t.Fatal(backTitle(s), s.Open())
	}
	s.Back()
	s.Back()
	s.Back()
	if backTitle(s) != "" {
		t.Fatal(backTitle(s))
	}
	if s.Section() != tray.RoutinesWindow || s.Shown() != (Destination{Kind: tray.RoutinesWindow}) {
		t.Fatalf("%+v", s)
	}
}

func TestOpeningFromInsideStaysInTheSection(t *testing.T) {
	s := New(tray.SetupWindow)
	s.Push(routine("standup"))
	if s.Section() != tray.SetupWindow || s.Shown() != routine("standup") {
		t.Fatalf("%+v", s)
	}
	s.Show(routine("open-meet"))
	s.Push(stream("cal"))
	s.Push(routine("other"))
	if !slices.Equal(s.Path(), []Destination{routine("open-meet"), stream("cal"), routine("other")}) {
		t.Fatalf("%+v", s.Path())
	}
	s.Push(stream("cal"))
	if !slices.Equal(s.Path(), []Destination{routine("open-meet"), stream("cal")}) {
		t.Fatalf("%+v", s.Path())
	}
	s.Push(Destination{Kind: tray.SettingsWindow})
	if s.Section() != tray.SettingsWindow || len(s.Path()) > 0 {
		t.Fatalf("%+v", s)
	}
}

func TestWhatsDeletedCloses(t *testing.T) {
	s := New(tray.RoutinesWindow)
	s.Show(routine("open-meet"))
	s.Push(stream("cal"))
	s.Removed(routine("open-meet"))
	if s.Section() != tray.RoutinesWindow || len(s.Path()) > 0 {
		t.Fatalf("%+v", s)
	}
	s.Removed(routine("gone"))
	if s.Shown() != (Destination{Kind: tray.RoutinesWindow}) {
		t.Fatalf("%+v", s)
	}
}

func TestAWindowOpenedOnSomethingGoesBackToItsSection(t *testing.T) {
	s := Showing(stream("cal"))
	if s.Section() != tray.HooksWindow || s.Shown() != stream("cal") || backTitle(s) != "Hooks" {
		t.Fatalf("%+v", s)
	}
	s.Back()
	if s.Shown() != (Destination{Kind: tray.HooksWindow}) || s.CanGoBack() || !s.CanGoForward() {
		t.Fatalf("%+v", s)
	}
	if Showing(Destination{Kind: tray.SettingsWindow}).CanGoBack() {
		t.Fatal("Back on a window opened on Settings")
	}
}

func TestBackAndForwardGoThroughWhereItsBeen(t *testing.T) {
	s := New(tray.RoutinesWindow)
	s.Push(routine("standup"))
	s.Select(tray.NotificationsWindow)
	s.Push(routine("open-meet"))
	s.Push(stream("cal"))
	if backTitle(s) != "open-meet" || s.CanGoForward() {
		t.Fatalf("%+v", s)
	}
	var titles []string
	for s.CanGoBack() {
		titles = append(titles, backTitle(s))
		s.Back()
	}
	if !slices.Equal(titles, []string{"open-meet", "Notifications", "standup", "Routines"}) || s.Shown() != (Destination{Kind: tray.RoutinesWindow}) {
		t.Fatalf("%q %+v", titles, s)
	}
	s.Forward()
	s.Forward()
	if s.Section() != tray.NotificationsWindow || s.Shown() != (Destination{Kind: tray.NotificationsWindow}) || !s.CanGoForward() {
		t.Fatalf("%+v", s)
	}
	s.Select(tray.SettingsWindow)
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
	s := New(tray.RoutinesWindow)
	for i := range HistoryLimit + 10 {
		s.Push(routine(strconv.Itoa(i)))
	}
	n := 0
	for ; s.CanGoBack(); n++ {
		s.Back()
	}
	if n != HistoryLimit-1 {
		t.Fatalf("%d steps back", n)
	}
}
