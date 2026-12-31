package views

import (
	"fmt"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/schedule"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func scheduleText(expr string) string {
	if expr == "" {
		return ""
	}
	return schedule.Text(expr)
}

func hookWhen(f engine.HookFacts) string {
	switch {
	case f.On != nil:
		return "When " + onText(*f.On, f.Expect)
	case f.Schedule != "":
		return scheduleText(f.Schedule)
	}
	return "By hand"
}

func onText(on automations.On, e *automations.Expect) string {
	if e == nil {
		return on.String()
	}
	return on.String() + ", or when none comes within " + e.Grace + " of each scheduled time (" + words.Uncapitalize(scheduleText(e.Schedule)) + ")"
}

func eachRunText(f engine.HookFacts) string {
	switch f.EachRun {
	case settings.EachRunStandsAlone:
		return "Stands on its own (gaps within " + f.CatchUpWindow + ")"
	case settings.EachRunSupersedes:
		return "Replaces the last"
	}
	return ""
}

func rateText(rate int) string {
	if rate <= 0 {
		return ""
	}
	return fmt.Sprintf("At most %d runs an hour", rate)
}

func stalenessText(staleness string) string {
	if staleness == "" {
		return ""
	}
	return "Runs up to " + staleness + " late"
}

func wontRun(name string, unmet []said.Text) string {
	if len(unmet) == 0 {
		return ""
	}
	whats := make([]string, len(unmet))
	for i, what := range unmet {
		whats[i] = strings.TrimPrefix(what.String(), name+": ")
	}
	return "It won't run: " + strings.Join(whats, "; ") + "."
}

func runningText(f engine.AppFacts) string {
	switch {
	case !f.Trusted:
		return "Unknown until trusted"
	case f.RunningError != "":
		return "Unknown: " + f.RunningError
	case f.Running:
		return "Running"
	}
	return "Not running"
}

func permissionStateText(s permissions.Status) string { return s.Text() }

func modeText(f engine.StreamFacts) string {
	switch {
	case f.Mode == streams.ModePoll:
		return "Polls every " + f.Interval
	case f.Mode != "":
		return "Runs live"
	}
	return ""
}
