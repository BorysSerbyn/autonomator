package cli

import "time"

type RunStatus struct {
	SchemaVersion           int             `json:"schemaVersion"`
	ValidUntil              *time.Time      `json:"validUntil,omitempty"`
	Health                  string          `json:"health"`
	Busy                    bool            `json:"busy"`
	Summary                 string          `json:"summary,omitempty"`
	Reasons                 []Reason        `json:"reasons,omitempty"`
	SetupLeft               []string        `json:"setupLeft,omitempty"`
	Routines                []RoutineStatus `json:"routines"`
	PendingAcknowledgements int             `json:"pendingAcknowledgements,omitempty"`
	Waiting                 []Waiting       `json:"waiting,omitempty"`
	Hooks                   []RoutineStatus `json:"hooks,omitempty"`
	Remotes                 []RemoteStatus  `json:"remotes,omitempty"`
}

type Reason struct {
	Text        string `json:"text"`
	Detail      string `json:"detail,omitempty"`
	Run         string `json:"run,omitempty"`
	Failed      bool   `json:"failed,omitempty"`
	Routine     string `json:"routine,omitempty"`
	Hook        bool   `json:"hook,omitempty"`
	Watcher     string `json:"watcher,omitempty"`
	Acknowledge bool   `json:"acknowledge,omitempty"`
	Setup       bool   `json:"setup,omitempty"`
	Gaps        bool   `json:"gaps,omitempty"`
	Remote      string `json:"remote,omitempty"`
}

type Waiting struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type RoutineStatus struct {
	Name       string      `json:"name"`
	Enabled    bool        `json:"enabled"`
	Health     string      `json:"health,omitempty"`
	Summary    string      `json:"summary,omitempty"`
	Problem    string      `json:"problem,omitempty"`
	NextRunAt  *time.Time  `json:"nextRunAt,omitempty"`
	LastRun    *LastRun    `json:"lastRun,omitempty"`
	Gaps       int         `json:"gaps,omitempty"`
	CatchingUp *CatchingUp `json:"catchingUp,omitempty"`
	Running    bool        `json:"running,omitempty"`
}

type CatchingUp struct {
	StartedAt time.Time `json:"startedAt"`
	Done      int       `json:"done"`
	Failed    int       `json:"failed"`
	Left      int       `json:"left"`
}

func (s *RunStatus) Routine(name string) *RoutineStatus {
	if s == nil {
		return nil
	}
	for i := range s.Routines {
		if s.Routines[i].Name == name {
			return &s.Routines[i]
		}
	}
	return nil
}

func (s *RunStatus) Hook(name string) *RoutineStatus {
	if s == nil {
		return nil
	}
	for i := range s.Hooks {
		if s.Hooks[i].Name == name {
			return &s.Hooks[i]
		}
	}
	return nil
}

const SupportedSchemaVersion = 2

type Notification struct {
	ID             string     `json:"id"`
	At             time.Time  `json:"at"`
	Title          string     `json:"title"`
	Body           string     `json:"body,omitempty"`
	Source         string     `json:"source"`
	Waiting        bool       `json:"waiting"`
	Routine        string     `json:"routine,omitempty"`
	Run            string     `json:"run,omitempty"`
	Hook           bool       `json:"hook,omitempty"`
	Acknowledge    bool       `json:"acknowledge,omitempty"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty"`
	Urgent         bool       `json:"urgent,omitempty"`
	URL            string     `json:"url,omitempty"`
	Remote         string     `json:"remote,omitempty"`
}

func (n Notification) DisplayTitle() string {
	if n.Remote == "" {
		return n.Title
	}
	return n.Remote + ": " + n.Title
}

type ClickOutput struct {
	Notification string `json:"notification"`
	Action       string `json:"action"`
	Routine      string `json:"routine,omitempty"`
	Run          string `json:"run,omitempty"`
	Hook         bool   `json:"hook,omitempty"`
	Gaps         bool   `json:"gaps,omitempty"`
	Watcher      string `json:"watcher,omitempty"`
	URL          string `json:"url,omitempty"`
}

type UpdateOutput struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"updateAvailable"`
	InProgress      bool   `json:"inProgress"`
	Started         bool   `json:"started,omitempty"`
	Note            string `json:"note,omitempty"`
}

type UpdateStatus struct {
	Current          string     `json:"current"`
	Development      bool       `json:"development"`
	Automatic        bool       `json:"automatic"`
	Setting          string     `json:"setting"`
	AutomaticBlocked string     `json:"automaticBlocked,omitempty"`
	CheckedAt        *time.Time `json:"checkedAt,omitempty"`
	CheckError       string     `json:"checkError,omitempty"`
	Latest           string     `json:"latest,omitempty"`
	UpdateAvailable  bool       `json:"updateAvailable"`
	Waiting          string     `json:"waiting,omitempty"`
	Installing       bool       `json:"installing"`
	InstallingTag    string     `json:"installingTag,omitempty"`
}

type Notes struct {
	Tag   string `json:"tag"`
	Notes string `json:"notes"`
	URL   string `json:"url,omitempty"`
}

type UpdateProgress struct {
	State     string     `json:"state"`
	Tag       string     `json:"tag,omitempty"`
	Step      string     `json:"step,omitempty"`
	Detail    string     `json:"detail,omitempty"`
	StartedAt *time.Time `json:"startedAt,omitempty"`
	Error     string     `json:"error,omitempty"`
	Log       string     `json:"log,omitempty"`
}

type errorOutput struct {
	Error string `json:"error"`
}

type RunningOutput struct {
	Scheduler string `json:"scheduler"`
	Changed   bool   `json:"changed"`
}

type Paths struct {
	FrontendLog string `json:"frontendLog"`
}
