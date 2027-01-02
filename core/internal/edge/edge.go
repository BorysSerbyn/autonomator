package edge

import "strings"

const (
	Tree   = "automations"
	Noun   = "automation"
	Nouns  = Noun + "s"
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
	"{Noun}", Noun, "{Nouns}", Nouns, "{Titles}", Titles, "{Tree}", Tree,
)

func Fill(text string) string { return placeholders.Replace(text) }

const (
	IconClock     = "clock"
	IconBolt      = "bolt"
	IconGear      = "gear"
	IconHome      = "home"
	IconWave      = "wave"
	IconKey       = "key"
	IconPlug      = "plug"
	IconLock      = "lock"
	IconWindow    = "window"
	IconServer    = "server"
	IconWrench    = "wrench"
	IconCircle    = "circle"
	IconEye       = "eye"
	IconSliders   = "sliders"
	IconHand      = "hand"
	IconPerson    = "person"
	IconArrow     = "arrow"
	IconGraph     = "graph"
	IconLoop      = "loop"
	IconHistory   = "history"
	IconBell      = "bell"
	IconChecklist = "checklist"
	IconGet       = "get"
	IconGauge     = "gauge"
	IconDone      = "done"
	IconPlay      = "play"
	IconDatabase  = "database"
	IconPen       = "pen"
	IconSteps     = "steps"
	IconLayers    = "layers"
	IconGlobe     = "globe"
	IconTurns     = "turns"
	IconHook      = "hook"
	IconHourglass = "hourglass"
	IconRings     = "rings"
)

func Icon(section string, run bool) string {
	switch {
	case section == EventNouns:
		return IconBolt
	case run:
		return IconClock
	}
	return IconGear
}
