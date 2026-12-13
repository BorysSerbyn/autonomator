package views

import (
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const automaticUpdates = "New releases install by themselves as soon as no " + edge.ClockNoun + " or " + edge.EventNoun + " is running. A notification tells you when one is installed."

type UpdateStatus struct {
	Current          string     `json:"current" desc:"Current is this build's version, Development whether it's a\ndevelopment build rather than a release."`
	Development      bool       `json:"development"`
	Automatic        bool       `json:"automatic" desc:"Automatic is whether automatic updates are on (the update.auto\nsetting, named by Setting)."`
	Setting          string     `json:"setting"`
	AutomaticText    string     `json:"automaticText" desc:"AutomaticText says what automatic updates do, in words."`
	AutomaticBlocked string     `json:"automaticBlocked,omitempty" desc:"AutomaticBlocked says why this install isn't updated automatically,\neven with them on; empty when it is."`
	CheckedAt        *time.Time `json:"checkedAt,omitempty" desc:"CheckedAt is when the latest release was last asked for, CheckError\nwhy that failed."`
	CheckError       string     `json:"checkError,omitempty"`
	Latest           string     `json:"latest,omitempty" desc:"Latest is the newest release the last check found (\"\" when there are\nnone, or none was found yet); UpdateAvailable whether it's newer than\nthis build."`
	UpdateAvailable  bool       `json:"updateAvailable"`
	Waiting          string     `json:"waiting,omitempty" desc:"Waiting says why the newer release isn't installing by itself yet (or\nwon't), in words, while automatic updates are on."`
	Installing       bool       "json:\"installing\" desc:\"Installing is true while an update installs, and InstallingTag the\\nrelease, once known (`update progress` says what it's doing).\""
	InstallingTag    string     `json:"installingTag,omitempty"`
}

func Update(f engine.UpdateFacts) UpdateStatus {
	return UpdateStatus{AutomaticText: automaticUpdates, Current: f.Current, Development: f.Development, Automatic: f.Automatic, Setting: f.Setting, AutomaticBlocked: f.AutomaticBlocked, CheckedAt: f.CheckedAt, CheckError: f.CheckError, Latest: f.Latest, UpdateAvailable: f.UpdateAvailable, Waiting: Say(f.Waiting), Installing: f.Installing, InstallingTag: f.InstallingTag}
}

const (
	installNote = "It downloads the release, checks it's genuine and installs it, in under a minute; the app restarts when it's done."
	buildNote   = "It builds the release from the source checkout and installs it, which takes a few minutes; the app restarts when it's done."
)

func Updated(r engine.UpdateOutput) engine.UpdateOutput {
	switch {
	case !r.UpdateAvailable:
	case r.Builds:
		r.Note = buildNote
	default:
		r.Note = installNote
	}
	return r
}

func DescribeUpdate(r engine.UpdateOutput) string { return Say(r.Result()) }

func Progress(p engine.UpdateProgress) engine.UpdateProgress {
	if !p.StepSays.IsZero() {
		p.Step, p.StepSays = strings.TrimSuffix(Say(p.StepSays), "."), said.Text{}
	}
	if !p.ErrorSays.IsZero() {
		p.Error, p.ErrorSays = Say(p.ErrorSays), said.Text{}
	}
	switch p.State {
	case "none":
		p.Text = "No update has run."
	case "failed":
		p.Text = "The update failed: " + p.Error
	case "done":
		p.Text = p.Step + "."
	default:
		p.Text = "Updating"
		if p.Tag != "" {
			p.Text += " to " + p.Tag
		}
		if p.Step != "" {
			p.Text += ": " + p.Step
		}
	}
	return p
}

func init() {
	format("update-stopped", "it stopped before it finished (log: %s)")
	fixed("update-checking", "Checking for the latest release")
	fixed("update-starting", "Starting the update")
	format("update-building", "Building %s from the source checkout")
	format("update-downloading", "Downloading %s")
	format("update-verifying", "Checking %s is genuine")
	format("update-installing", "Installing %s")
	says("update-result", func(t said.Text) string {
		current, latest := t.Arg(0), t.Arg(1)
		switch {
		case latest == "":
			return fmt.Sprintf("No releases yet (this is %s).", current)
		case t.Arg(2) == "true":
			return fmt.Sprintf("Updated %s → %s.", current, strings.TrimPrefix(latest, "v"))
		case t.Arg(3) == "true":
			return fmt.Sprintf("%s is available (this is %s). Run `%s update` to install it.", latest, current, product.Command)
		}
		return fmt.Sprintf("Up to date (this is %s; latest release %s).", current, latest)
	})
	says("update-failed", func(t said.Text) string {
		title := "Couldn't update"
		if t.Arg(0) != "" {
			title += " to " + t.Arg(0)
		}
		if t.Arg(1) != "" {
			title += " automatically"
		}
		return title
	})
	says("update-failed-body", func(t said.Text) string {
		body := Say(t.Inner(0))
		if t.Arg(0) != "" {
			body += "\n" + product.Name + " " + t.Arg(1) + " keeps working."
		}
		return body
	})
	says("updated-to", func(t said.Text) string { return product.Name + " updated to " + t.Arg(0) })
	says("updated-body", func(t said.Text) string {
		if t.Arg(0) != "" {
			return "Installed automatically. Click to see what's new."
		}
		return "Click to see what's new."
	})
	format("waiting-no-download", "%s has no download for this computer, so it isn't installed automatically")
	says("waiting-retry", func(t said.Text) string {
		at, _ := time.Parse(time.RFC3339, t.Arg(1))
		return "The automatic update to " + t.Arg(0) + " didn't finish; it's tried again after " + words.Soon(at, time.Now())
	})
	says("waiting-busy", func(t said.Text) string {
		return t.Arg(0) + " installs automatically once nothing is running (" + Say(t.Inner(0)) + ")"
	})
	format("busy-running", "%s is running")
	fixed("busy-unreadable", "run status can't be read")
}
