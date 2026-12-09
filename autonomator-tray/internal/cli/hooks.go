package cli

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

type On struct {
	Watcher string `json:"watcher"`
	Type    string `json:"type,omitempty"`
	Label   string `json:"label,omitempty"`
}

type WatcherEvent struct {
	Type  string   `json:"type"`
	Label string   `json:"label"`
	Hooks []string `json:"hooks"`
}

type HookInfo struct {
	Name         string           `json:"name"`
	Kind         string           `json:"kind,omitempty"`
	Path         string           `json:"path"`
	Description  string           `json:"description,omitempty"`
	On           On               `json:"on"`
	Batch        bool             `json:"batch,omitempty"`
	Enabled      bool             `json:"enabled"`
	Staleness    string           `json:"staleness"`
	Timeout      string           `json:"timeout"`
	Rate         int              `json:"rate"`
	Folder       string           `json:"folder,omitempty"`
	Trusted      bool             `json:"trusted"`
	Untrusted    string           `json:"untrusted,omitempty"`
	TurnOn       bool             `json:"turnOn,omitempty"`
	Problem      string           `json:"problem,omitempty"`
	Servers      []string         `json:"servers,omitempty"`
	Tools        []string         `json:"tools,omitempty"`
	BuiltinTools []string         `json:"builtinTools,omitempty"`
	Model        string           `json:"model,omitempty"`
	Program      *ProgramInfo     `json:"program,omitempty"`
	LastRun      *LastRun         `json:"lastRun,omitempty"`
	Permissions  []PermissionNeed `json:"permissions,omitempty"`
	Remote       string           `json:"remote,omitempty"`
	RemoteState  string           `json:"remoteState,omitempty"`
	Health       string           `json:"health,omitempty"`
	Summary      string           `json:"summary,omitempty"`
	Running      bool             `json:"running,omitempty"`
	Actions      []string         `json:"actions,omitempty"`
	Occurrences
}

func (h HookInfo) IsProgram() bool { return h.Kind == "program" }

func (h HookInfo) Can(action string) bool { return slices.Contains(h.Actions, action) }

type HookDetail struct {
	HookInfo
	Source  string       `json:"source"`
	Watcher *WatcherInfo `json:"watcher,omitempty"`
	GapList []Gap        `json:"gapList,omitempty"`
}

type WatcherInfo struct {
	Name        string           `json:"name"`
	Path        string           `json:"path"`
	Description string           `json:"description,omitempty"`
	Mode        string           `json:"mode"`
	Interval    string           `json:"interval,omitempty"`
	Timeout     string           `json:"timeout,omitempty"`
	Executable  string           `json:"executable"`
	Checksum    string           `json:"checksum,omitempty"`
	Args        []string         `json:"args"`
	Secrets     []ProgramSecret  `json:"secrets"`
	Enabled     bool             `json:"enabled"`
	Trusted     bool             `json:"trusted"`
	Untrusted   string           `json:"untrusted,omitempty"`
	Hooks       []string         `json:"hooks"`
	LastPollAt  *time.Time       `json:"lastPollAt,omitempty"`
	StartedAt   *time.Time       `json:"startedAt,omitempty"`
	LastEventAt *time.Time       `json:"lastEventAt,omitempty"`
	Error       string           `json:"error,omitempty"`
	ErrorAt     *time.Time       `json:"errorAt,omitempty"`
	Permissions []PermissionNeed `json:"permissions,omitempty"`
	Events      []WatcherEvent   `json:"events,omitempty"`
	Hint        string           `json:"hint,omitempty"`
	Remote      string           `json:"remote,omitempty"`
	RemoteState string           `json:"remoteState,omitempty"`
	Actions     []string         `json:"actions,omitempty"`
}

func (w WatcherInfo) Can(action string) bool { return slices.Contains(w.Actions, action) }

type WatcherDetail struct {
	WatcherInfo
	Source string `json:"source"`
}

func (w WatcherInfo) Program() ProgramInfo {
	return ProgramInfo{Executable: w.Executable, Checksum: w.Checksum, Args: w.Args, Secrets: w.Secrets}
}

type WatcherTrustOutput struct {
	Watcher     string           `json:"watcher"`
	Mode        string           `json:"mode"`
	Program     ProgramInfo      `json:"program"`
	Events      []WatcherEvent   `json:"events,omitempty"`
	Changes     []string         `json:"changes"`
	Trusted     bool             `json:"trusted"`
	Permissions []PermissionNeed `json:"permissions,omitempty"`
}

type Event struct {
	ID      string         `json:"id"`
	Type    string         `json:"type"`
	At      time.Time      `json:"at"`
	Watcher string         `json:"watcher,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
}

func (e Event) DataText() string {
	if len(e.Data) == 0 {
		return ""
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(e.Data); err != nil {
		return fmt.Sprint(e.Data)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

type FireOutput struct {
	Kind    string      `json:"kind,omitempty"`
	Text    string      `json:"text,omitempty"`
	Reason  string      `json:"reason,omitempty"`
	Outcome string      `json:"outcome,omitempty"`
	DryRun  bool        `json:"dryRun,omitempty"`
	Program *ProgramRun `json:"program,omitempty"`
}

func (c CLI) Hooks() ([]HookInfo, error) {
	var out []HookInfo
	return out, c.call(&out, "hooks", "list")
}

func (c CLI) Hook(name string) (HookDetail, error) {
	var out HookDetail
	return out, c.call(&out, "hooks", "show", name)
}

func (c CLI) HookTrustCheck(name string) (TrustOutput, error) {
	var out TrustOutput
	return out, c.call(&out, "hooks", "trust", name, "--check")
}

func (c CLI) TrustHook(name string, turnOn bool) error {
	args := []string{"hooks", "trust", name, "--yes"}
	if turnOn {
		args = append(args, "--resume")
	}
	var out TrustOutput
	return c.call(&out, args...)
}

func (c CLI) SetHookPaused(name string, paused bool) error {
	verb := "resume"
	if paused {
		verb = "pause"
	}
	var out map[string]any
	return c.call(&out, "hooks", verb, name)
}

func (c CLI) DeleteHook(name string) error {
	var out map[string]any
	return c.call(&out, "hooks", "delete", name)
}

func (c CLI) FireHook(name, event string, dryRun bool) (FireOutput, error) {
	args := []string{"hooks", "fire", name, "--event-json", event}
	if dryRun {
		args = append(args, "--dry-run")
	}
	stdout, err := c.exec(0, append(args, "--json"))
	var out FireOutput
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(stdout, &out); err != nil {
		return out, &Failure{Message: fmt.Sprintf("%s answered something unexpected: %v", c.Command, err)}
	}
	return out, nil
}

func (c CLI) Watchers() ([]WatcherInfo, error) {
	var out []WatcherInfo
	return out, c.call(&out, "watchers", "list")
}

func (c CLI) Watcher(name string) (WatcherDetail, error) {
	var out WatcherDetail
	return out, c.call(&out, "watchers", "show", name)
}

func (c CLI) WatcherTrustCheck(name string) (WatcherTrustOutput, error) {
	var out WatcherTrustOutput
	return out, c.call(&out, "watchers", "trust", name, "--check")
}

func (c CLI) TrustWatcher(name string) error {
	var out WatcherTrustOutput
	return c.call(&out, "watchers", "trust", name, "--yes")
}

func (c CLI) SetWatcherPaused(name string, paused bool) error {
	verb := "resume"
	if paused {
		verb = "pause"
	}
	var out map[string]any
	return c.call(&out, "watchers", verb, name)
}

func (c CLI) DeleteWatcher(name string) error {
	var out map[string]any
	return c.call(&out, "watchers", "delete", name)
}
