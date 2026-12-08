package cli

import "time"

// What the tray reads of the core's JSON: only the fields it shows or acts
// on, named as contracts/ names them (TestTypesMatchTheContracts checks it).

// RunStatus is `status --json` and each line of `status --watch`.
type RunStatus struct {
	SchemaVersion int        `json:"schemaVersion"`
	ValidUntil    *time.Time `json:"validUntil,omitempty"`
	// Health is ok, attention (only that a notification needs
	// acknowledgement: yellow), error or none.
	Health    string          `json:"health"`
	Busy      bool            `json:"busy"`
	Summary   string          `json:"summary,omitempty"`
	Reasons   []Reason        `json:"reasons,omitempty"`
	SetupLeft []string        `json:"setupLeft,omitempty"`
	Routines  []RoutineStatus `json:"routines"`
	// PendingAcknowledgements is how many notifications wait for me to
	// acknowledge them; Waiting are they (oldest first).
	PendingAcknowledgements int       `json:"pendingAcknowledgements,omitempty"`
	Waiting                 []Waiting `json:"waiting,omitempty"`
	// Hooks are the hooks, as routines are (absent when there are none): a
	// hook is never among Routines.
	Hooks   []RoutineStatus `json:"hooks,omitempty"`
	Remotes []RemoteStatus  `json:"remotes,omitempty"`
}

// Reason is one thing making health error, in the core's words.
type Reason struct {
	Text   string `json:"text"`
	Detail string `json:"detail,omitempty"`
	// Run is the run it's about, if any (as `runs show` takes it).
	Run string `json:"run,omitempty"`
	// Failed is true when it's about a run that failed, needs a sign-in, or
	// was skipped or missed: it shows with a red dot, and opens the run.
	Failed bool `json:"failed,omitempty"`
	// Routine is the routine it's about; a hook's name when Hook is true.
	Routine string `json:"routine,omitempty"`
	Hook    bool   `json:"hook,omitempty"`
	// Watcher is the watcher it's about (its hooks hear nothing while it's
	// wrong), when it's one's.
	Watcher string `json:"watcher,omitempty"`
	// Acknowledge is true when it's about notifications waiting for me to
	// acknowledge them (the menu's acknowledgement line shows them).
	Acknowledge bool `json:"acknowledge,omitempty"`
	// Setup is true when it's about setup's steps still to do (turning on
	// what isn't trusted among them): choosing it opens setup.
	Setup bool `json:"setup,omitempty"`
	// Gaps is true when it's about a routine's or hook's gaps to catch up
	// or dismiss (yellow): choosing it opens its screen on resolving them.
	Gaps   bool   `json:"gaps,omitempty"`
	Remote string `json:"remote,omitempty"`
}

// Waiting is a notification waiting for me to acknowledge it.
type Waiting struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// RoutineStatus is one routine's entry in the status.
type RoutineStatus struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Health  string `json:"health,omitempty"`
	Summary string `json:"summary,omitempty"`
	// Problem says why it can't be scheduled.
	Problem   string     `json:"problem,omitempty"`
	NextRunAt *time.Time `json:"nextRunAt,omitempty"`
	LastRun   *LastRun   `json:"lastRun,omitempty"`
	// Gaps is how many gaps it has (its runs stand alone); CatchingUp, its
	// catch-up while one runs.
	Gaps       int         `json:"gaps,omitempty"`
	CatchingUp *CatchingUp `json:"catchingUp,omitempty"`
}

// CatchingUp is a catch-up under way: of the gaps it took, how many were
// caught up, failed again and are still to run.
type CatchingUp struct {
	StartedAt time.Time `json:"startedAt"`
	Done      int       `json:"done"`
	Failed    int       `json:"failed"`
	Left      int       `json:"left"`
}

// Routine is a routine's entry in the status (nil: none).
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

// Hook is a hook's entry in the status (nil: none).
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

// SupportedSchemaVersion is the run status version the tray reads.
const SupportedSchemaVersion = 2

// Notification is one of the app's own notifications (`notifications list
// --json`).
type Notification struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"`
	Title string    `json:"title"`
	Body  string    `json:"body,omitempty"`
	// Source is what made it: system (the app's own) or run (what a routine
	// or hook asked for in its run).
	Source string `json:"source"`
	// Waiting is true while it waits for me to acknowledge it.
	Waiting bool `json:"waiting"`
	// Routine and Run are what it's about (Hook: Routine names a hook).
	Routine string `json:"routine,omitempty"`
	Run     string `json:"run,omitempty"`
	Hook    bool   `json:"hook,omitempty"`
	// Acknowledge is true when it waits for me to acknowledge it, until
	// AcknowledgedAt; Urgent breaks through do-not-disturb.
	Acknowledge    bool       `json:"acknowledge,omitempty"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty"`
	Urgent         bool       `json:"urgent,omitempty"`
	// URL is a link it's about (http or https): clicking it opens it.
	URL    string `json:"url,omitempty"`
	Remote string `json:"remote,omitempty"`
}

// DisplayTitle is its title, labelled with its remote.
func (n Notification) DisplayTitle() string {
	if n.Remote == "" {
		return n.Title
	}
	return n.Remote + ": " + n.Title
}

// ClickOutput is `notifications open --json`: what a click shows.
type ClickOutput struct {
	Notification string `json:"notification"`
	// Action is open-url, show-run (Routine, on its Run if any),
	// show-watcher (Watcher), show-updates (the window's Updates),
	// show-setup (the window's Setup) or show-app.
	Action  string `json:"action"`
	Routine string `json:"routine,omitempty"`
	Run     string `json:"run,omitempty"`
	// Hook is true when Routine names a hook; Gaps, with show-run, that
	// it's about its gaps (a catch-up's end).
	Hook    bool   `json:"hook,omitempty"`
	Gaps    bool   `json:"gaps,omitempty"`
	Watcher string `json:"watcher,omitempty"`
	// URL is what open-url opens (a link the notification is about).
	URL string `json:"url,omitempty"`
}

// UpdateOutput is `update --check --json` and `update --detach --json`.
type UpdateOutput struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"updateAvailable"`
	InProgress      bool   `json:"inProgress"`
	Started         bool   `json:"started,omitempty"`
	Note            string `json:"note,omitempty"`
}

// UpdateStatus is `update status --json`: where updates stand.
type UpdateStatus struct {
	Current     string `json:"current"`
	Development bool   `json:"development"`
	// Automatic is whether automatic updates are on: the setting Setting.
	Automatic        bool       `json:"automatic"`
	Setting          string     `json:"setting"`
	AutomaticBlocked string     `json:"automaticBlocked,omitempty"`
	CheckedAt        *time.Time `json:"checkedAt,omitempty"`
	CheckError       string     `json:"checkError,omitempty"`
	Latest           string     `json:"latest,omitempty"`
	UpdateAvailable  bool       `json:"updateAvailable"`
	// Waiting says why the newer release isn't installing by itself yet.
	Waiting       string `json:"waiting,omitempty"`
	Installing    bool   `json:"installing"`
	InstallingTag string `json:"installingTag,omitempty"`
}

// Notes is `update notes --json`: a release's notes (Markdown).
type Notes struct {
	Tag   string `json:"tag"`
	Notes string `json:"notes"`
	URL   string `json:"url,omitempty"`
}

// UpdateProgress is `update progress --json`.
type UpdateProgress struct {
	// State is none, installing, done or failed.
	State     string     `json:"state"`
	Tag       string     `json:"tag,omitempty"`
	Step      string     `json:"step,omitempty"`
	Detail    string     `json:"detail,omitempty"`
	StartedAt *time.Time `json:"startedAt,omitempty"`
	Error     string     `json:"error,omitempty"`
	Log       string     `json:"log,omitempty"`
}

// errorOutput is what a command given --json prints when it fails.
type errorOutput struct {
	Error string `json:"error"`
}

// RunningOutput is `login-items start --json` and `login-items stop --json`.
type RunningOutput struct {
	// Scheduler is running or stopped.
	Scheduler string `json:"scheduler"`
	Changed   bool   `json:"changed"`
}

// Paths is `paths --json`: only what the tray uses.
type Paths struct {
	// FrontendLog is where the tray logs.
	FrontendLog string `json:"frontendLog"`
}
