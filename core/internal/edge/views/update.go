package views

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

const automaticUpdates = "New releases install by themselves as soon as no " + edge.Noun + " is running. A notification tells you when one is installed."

type UpdateStatus struct {
	Current          string                `json:"current" desc:"Current is this build's version, Development whether it's a\ndevelopment build rather than a release."`
	Development      bool                  `json:"development"`
	Automatic        bool                  `json:"automatic" desc:"Automatic is whether automatic updates are on (the update.auto\nsetting, named by Setting)."`
	Setting          string                `json:"setting"`
	AutomaticText    string                `json:"automaticText" desc:"AutomaticText says what automatic updates do, in words."`
	AutomaticBlocked string                `json:"automaticBlocked,omitempty" desc:"AutomaticBlocked says why this install isn't updated automatically,\neven with them on; empty when it is."`
	CheckedAt        *time.Time            `json:"checkedAt,omitempty" desc:"CheckedAt is when the latest release was last asked for, CheckError\nwhy that failed."`
	CheckError       string                `json:"checkError,omitempty"`
	Latest           string                `json:"latest,omitempty" desc:"Latest is the newest release the last check found (\"\" when there are\nnone, or none was found yet); UpdateAvailable whether it's newer than\nthis build."`
	UpdateAvailable  bool                  `json:"updateAvailable"`
	Waiting          string                `json:"waiting,omitempty" desc:"Waiting says why the newer release isn't installing by itself yet (or\nwon't), in words, while automatic updates are on."`
	Progress         engine.UpdateProgress "json:\"progress\" desc:\"Progress is the latest update's, as `update progress` gives it: installing\\nwhile one installs.\""
	Note             string                `json:"note,omitempty" desc:"Note says where updates stand in a few words while one installs or\nis available (\"Updating to v2.0.0…\", \"v2.0.0 available\"), and Badge in\none (Updating, New); both empty otherwise."`
	Badge            string                `json:"badge,omitempty"`
}

func Update(f engine.UpdateFacts) UpdateStatus {
	v := UpdateStatus{AutomaticText: automaticUpdates, Current: f.Current, Development: f.Development, Automatic: f.Automatic, Setting: f.Setting, AutomaticBlocked: f.AutomaticBlocked, CheckedAt: f.CheckedAt, CheckError: f.CheckError, Latest: f.Latest, UpdateAvailable: f.UpdateAvailable, Waiting: f.Waiting, Progress: f.Progress}
	switch {
	case f.Progress.State == "installing" && f.Progress.Tag != "":
		v.Note, v.Badge = "Updating to "+f.Progress.Tag+"…", "Updating"
	case f.Progress.State == "installing":
		v.Note, v.Badge = "Updating…", "Updating"
	case f.UpdateAvailable && f.Latest != "":
		v.Note, v.Badge = f.Latest+" available", "New"
	}
	return v
}
