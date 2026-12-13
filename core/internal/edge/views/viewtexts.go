package views

import (
	"fmt"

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
		return f.On.When()
	case f.Schedule != "":
		return scheduleText(f.Schedule)
	}
	return "By hand"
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

func wontRun(rows []engine.DependencyFacts) string {
	var labels []string
	for _, r := range rows {
		if r.Permission != nil && r.Permission.Blocks {
			labels = append(labels, r.Permission.Label)
		}
	}
	switch len(labels) {
	case 0:
		return ""
	case 1:
		return "It won't run until " + labels[0] + " is allowed."
	}
	return "It won't run until " + words.And(labels) + " are allowed."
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

func permissionStateText(s permissions.Status) string {
	switch s {
	case permissions.Granted:
		return "Allowed"
	case permissions.Missing:
		return "Not allowed"
	case permissions.Unknown:
		return "Can't be checked"
	case permissions.Unsupported:
		return "Not on this computer"
	}
	return "Not checked yet"
}

func modeText(f engine.StreamFacts) string {
	switch {
	case f.Mode == streams.ModePoll:
		return "Polls every " + f.Interval
	case f.Mode != "":
		return "Runs live"
	}
	return ""
}

func init() {
	says("permission-state", func(t said.Text) string { return permissionStateText(permissions.Status(t.Arg(0))) })
	says("resume-schedule", func(t said.Text) string { return "run it on its schedule (" + scheduleText(t.Arg(0)) + ")" })
}
