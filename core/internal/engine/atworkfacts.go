package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type AutomationsFacts struct {
	Each      []AutomationAtWork `json:"each"`
	Streams   []StreamFacts      `json:"streams"`
	Jobs      []JobFacts         `json:"jobs"`
	EndedLast *runstatus.Run     `json:"endedLast,omitempty"`
}

type AutomationAtWork struct {
	HookFacts
	RunIt     []TriggerFacts `json:"runIt"`
	RunMissed HookAtWork     `json:"runMissed"`
	RunGaps   HookAtWork     `json:"runGaps"`
	Unread    bool           `json:"unread,omitempty"`
}

type HookAtWork struct {
	Does     string         `json:"does"`
	Triggers []TriggerFacts `json:"triggers"`
}

type Standing string

const (
	Running  Standing = "running"
	Starting Standing = "starting"
	Queued   Standing = "queued"
	Held     Standing = "held"
	Over     Standing = "over"
)

var standsAs = map[looper.Standing]Standing{looper.IsStarting: Starting, looper.IsRunning: Running, looper.IsQueued: Queued, looper.IsPending: Held, looper.IsHeldUp: Held, looper.IsOver: Over}

type TriggerFacts struct {
	Stream string `json:"stream"`
	Event  string `json:"event,omitempty"`
	Part   string `json:"part,omitempty"`
}

type JobFacts struct {
	Of        string     `json:"of"`
	Taken     time.Time  `json:"taken"`
	SetOffBy  string     `json:"setOffBy"`
	Stands    Standing   `json:"stands"`
	Place     int        `json:"place,omitempty"`
	For       time.Time  `json:"for"`
	Events    []string   `json:"events,omitempty"`
	Came      time.Time  `json:"came"`
	LateAfter time.Time  `json:"lateAfter"`
	DryRun    bool       `json:"dryRun,omitempty"`
	Extra     bool       `json:"extra,omitempty"`
	WaitsFor  string     `json:"waitsFor,omitempty"`
	Runs      *RunsFacts `json:"runs,omitempty"`
}

type RunsFacts struct {
	Since      time.Time `json:"since"`
	StopsBy    time.Time `json:"stopsBy"`
	Executable string    `json:"executable,omitempty"`
	Uses       []string  `json:"uses,omitempty"`
	Folder     string    `json:"folder,omitempty"`
}
