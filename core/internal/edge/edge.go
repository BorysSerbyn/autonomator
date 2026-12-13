package edge

import "strings"

const (
	Tree   = "automations"
	Noun   = "automation"
	Title  = "Automation"
	Titles = "Automations"
)

const (
	ClockNoun   = "routine"
	ClockNouns  = ClockNoun + "s"
	ClockTitle  = "Routine"
	ClockTitles = ClockTitle + "s"
	EventNoun   = "hook"
	EventNouns  = EventNoun + "s"
	EventTitle  = "Hook"
	EventTitles = EventTitle + "s"
)

var placeholders = strings.NewReplacer(
	"{ClockNoun}", ClockNoun, "{ClockNouns}", ClockNouns, "{ClockTitle}", ClockTitle, "{ClockTitles}", ClockTitles,
	"{EventNoun}", EventNoun, "{EventNouns}", EventNouns, "{EventTitle}", EventTitle, "{EventTitles}", EventTitles,
	"{Noun}", Noun, "{Tree}", Tree,
)

func Fill(text string) string { return placeholders.Replace(text) }

func Icon(section string, run bool) string {
	switch {
	case section == EventNouns:
		return EventNoun
	case run:
		return ClockNoun
	}
	return "system"
}
