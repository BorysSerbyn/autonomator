package cli

import (
	"slices"
	"strconv"
	"time"
)

type RoutineInfo struct {
	Name         string                 `json:"name"`
	Kind         string                 `json:"kind,omitempty"`
	Path         string                 `json:"path"`
	Servers      []string               `json:"servers"`
	Tools        []string               `json:"tools"`
	Model        string                 `json:"model,omitempty"`
	Enabled      bool                   `json:"enabled"`
	ScheduleText string                 `json:"scheduleText,omitempty"`
	BuiltinTools []string               `json:"builtinTools"`
	Folder       string                 `json:"folder,omitempty"`
	Trusted      bool                   `json:"trusted"`
	Untrusted    string                 `json:"untrusted,omitempty"`
	TurnOn       bool                   `json:"turnOn,omitempty"`
	AgentModel   string                 `json:"agentModel,omitempty"`
	Next         *time.Time             `json:"next,omitempty"`
	LastRun      *LastRun               `json:"lastRun,omitempty"`
	Program      *ProgramInfo           `json:"program,omitempty"`
	Description  string                 `json:"description,omitempty"`
	Permissions  []PermissionDependency `json:"permissions,omitempty"`
	Remote       string                 `json:"remote,omitempty"`
	RemoteState  string                 `json:"remoteState,omitempty"`
	Health       string                 `json:"health,omitempty"`
	Summary      string                 `json:"summary,omitempty"`
	Running      bool                   `json:"running,omitempty"`
	Actions      []string               `json:"actions,omitempty"`
	Occurrences
}

type Occurrences struct {
	EachRun       string      `json:"eachRun,omitempty"`
	CatchUpWindow string      `json:"catchUpWindow,omitempty"`
	Gaps          int         `json:"gaps,omitempty"`
	CatchingUp    *CatchingUp `json:"catchingUp,omitempty"`
}

type Gap struct {
	Occurrence string    `json:"occurrence"`
	At         time.Time `json:"at"`
	Outcome    string    `json:"outcome,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	Run        string    `json:"run,omitempty"`
}

type CatchUpOutput struct {
	Routine string `json:"routine"`
	DryRun  bool   `json:"dryRun,omitempty"`
	Gaps    []Gap  `json:"gaps"`
	Left    int    `json:"left"`
	Warning string `json:"warning,omitempty"`
}

type Dismissed struct {
	Routine   string `json:"routine"`
	Dismissed []Gap  `json:"dismissed"`
	Gaps      int    `json:"gaps"`
}

type RoutineDetail struct {
	RoutineInfo
	Source  string `json:"source"`
	GapList []Gap  `json:"gapList,omitempty"`
}

func (r RoutineInfo) IsProgram() bool { return r.Kind == "program" }

func (r RoutineInfo) Can(action string) bool { return slices.Contains(r.Actions, action) }

type ProgramInfo struct {
	Executable string          `json:"executable"`
	Checksum   string          `json:"checksum,omitempty"`
	Args       []string        `json:"args"`
	Writes     bool            `json:"writes"`
	Secrets    []ProgramSecret `json:"secrets"`
}

type ProgramSecret struct {
	Name   string `json:"name"`
	Env    string `json:"env"`
	Stored bool   `json:"stored"`
}

type LastRun struct {
	ID        string     `json:"id,omitempty"`
	Trigger   string     `json:"trigger,omitempty"`
	StartedAt *time.Time `json:"startedAt,omitempty"`
	Outcome   string     `json:"outcome"`
	Reason    string     `json:"reason,omitempty"`
}

func (r *LastRun) InProgress() bool {
	return r != nil && (r.Outcome == "running" || r.Outcome == "queued")
}

type RunSummary struct {
	ID        string    `json:"id"`
	Trigger   string    `json:"trigger"`
	StartedAt time.Time `json:"startedAt"`
	Outcome   string    `json:"outcome"`
	Reason    string    `json:"reason,omitempty"`
	ToolCalls *int      `json:"toolCalls,omitempty"`
	CostUSD   *float64  `json:"costUsd,omitempty"`
	Dismissed bool      `json:"dismissed,omitempty"`
}

type RunEntry struct {
	ID         string      `json:"id"`
	Hook       bool        `json:"hook,omitempty"`
	Events     []Event     `json:"events,omitempty"`
	FinishedAt *time.Time  `json:"finishedAt,omitempty"`
	Outcome    string      `json:"outcome"`
	Reason     string      `json:"reason,omitempty"`
	Error      string      `json:"error,omitempty"`
	Result     *RunResult  `json:"result,omitempty"`
	Program    *ProgramRun `json:"program,omitempty"`
}

type ProgramRun struct {
	ExitCode        int    `json:"exitCode"`
	Summary         string `json:"summary,omitempty"`
	Output          string `json:"output,omitempty"`
	OutputTruncated bool   `json:"outputTruncated,omitempty"`
	DryRun          bool   `json:"dryRun"`
}

type RunResult struct {
	Text         string     `json:"text"`
	Writes       []Write    `json:"writes"`
	Calls        []ToolCall `json:"calls,omitempty"`
	DryRun       bool       `json:"dryRun"`
	Backend      string     `json:"backend"`
	InputTokens  int        `json:"inputTokens"`
	OutputTokens int        `json:"outputTokens"`
	CachedTokens int        `json:"cachedTokens"`
	Outcome      string     `json:"outcome,omitempty"`
	Case         string     `json:"case,omitempty"`
	Evidence     string     `json:"evidence,omitempty"`
}

type Write struct {
	Tool  string         `json:"tool"`
	Args  map[string]any `json:"args"`
	Error string         `json:"error,omitempty"`
}

type ToolCall struct {
	Tool        string         `json:"tool"`
	Args        map[string]any `json:"args"`
	Write       bool           `json:"write,omitempty"`
	At          *time.Time     `json:"at,omitempty"`
	Result      string         `json:"result,omitempty"`
	Error       string         `json:"error,omitempty"`
	Truncated   bool           `json:"truncated,omitempty"`
	ResultSize  int            `json:"resultSize,omitempty"`
	Intercepted bool           `json:"intercepted,omitempty"`
}

type Memory struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

func (c CLI) Routines() ([]RoutineInfo, error) {
	var out []RoutineInfo
	return out, c.call(&out, "routines", "list")
}

func (c CLI) Routine(name string) (RoutineDetail, error) {
	var out RoutineDetail
	return out, c.call(&out, "routines", "show", name)
}

func (c CLI) RoutineSettings(name string) ([]Setting, error) {
	var out []Setting
	return out, c.call(&out, "settings", "list", "--routine", name)
}

type RunsPage struct {
	Runs []RunSummary `json:"runs"`
	More bool         `json:"more"`
	Next string       `json:"next,omitempty"`
}

func (c CLI) Runs(routine string, limit int) ([]RunSummary, error) {
	var out RunsPage
	return out.Runs, c.call(&out, "runs", routine, "--limit", strconv.Itoa(limit))
}

func (c CLI) Run(id string) (RunEntry, error) {
	var out RunEntry
	return out, c.call(&out, "runs", "show", id)
}

func (c CLI) StartRun(routine string, dryRun bool) error {
	args := []string{"start", routine}
	if dryRun {
		args = append(args, "--dry-run")
	}
	var out map[string]any
	return c.call(&out, args...)
}

func (c CLI) StopRun(routine string) error {
	var out map[string]any
	return c.call(&out, "stop", routine)
}

func (c CLI) SetPaused(routine string, paused bool) error {
	verb := "resume"
	if paused {
		verb = "pause"
	}
	var out map[string]any
	return c.call(&out, "routines", verb, routine)
}

func (c CLI) DeleteRoutine(routine string) error {
	var out map[string]any
	return c.call(&out, "routines", "delete", routine)
}

func (c CLI) CatchUp(name string, hook, dryRun bool) (CatchUpOutput, error) {
	args := []string{gapsGroup(hook), "catch-up", name}
	if dryRun {
		args = append(args, "--dry-run")
	}
	var out CatchUpOutput
	return out, c.call(&out, args...)
}

func (c CLI) DismissAll(name string, hook bool) (Dismissed, error) {
	var out Dismissed
	return out, c.call(&out, gapsGroup(hook), "dismiss", name, "--all")
}

func gapsGroup(hook bool) string {
	if hook {
		return "hooks"
	}
	return "routines"
}

func (c CLI) Trust(routine string) (TrustOutput, error) {
	var out TrustOutput
	return out, c.call(&out, "routines", "trust", routine, "--yes")
}

func (c CLI) Memories(routine string) ([]Memory, error) {
	var out []Memory
	return out, c.call(&out, "memory", "list", "--routine", routine)
}

func (c CLI) AddMemory(routine, text string) error {
	_, err := c.Exec("memory", "add", "--routine", routine, "--json", "--", text)
	return err
}

func (c CLI) RemoveMemory(id string) error {
	_, err := c.Exec("memory", "rm", id)
	return err
}
