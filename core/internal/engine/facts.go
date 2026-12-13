package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type HookFacts struct {
	runstatus.Entry
	Remote        string                `json:"remote,omitempty"`
	RemoteState   runstatus.RemoteState `json:"remoteState,omitempty"`
	Called        string                `json:"called"`
	Path          string                `json:"path"`
	Description   string                `json:"description,omitempty"`
	Source        string                `json:"source,omitempty"`
	On            *hooks.On             `json:"on,omitempty"`
	When          string                `json:"when"`
	EachRunText   string                `json:"eachRunText,omitempty"`
	RateText      string                `json:"rateText,omitempty"`
	StalenessText string                `json:"stalenessText,omitempty"`
	WontRun       string                `json:"wontRun,omitempty"`
	Batch         bool                  `json:"batch,omitempty"`
	Tools         []string              `json:"tools"`
	BuiltinTools  []string              `json:"builtinTools"`
	Plugins       map[string]any        `json:"plugins,omitempty"`
	Model         string                `json:"model,omitempty"`
	Schedule      string                `json:"schedule,omitempty"`
	ScheduleText  string                `json:"scheduleText,omitempty"`
	Staleness     string                `json:"staleness,omitempty"`
	Timeout       string                `json:"timeout"`
	Rate          int                   `json:"rate,omitempty"`
	EachRun       string                `json:"eachRun,omitempty"`
	CatchUpWindow string                `json:"catchUpWindow,omitempty"`
	GapList       []runstatus.Gap       `json:"gapList,omitempty"`
	Effort        string                `json:"effort"`
	Folder        string                `json:"folder,omitempty"`
	Session       string                `json:"session"`
	AgentModel    string                `json:"agentModel,omitempty"`
	AgentEffort   string                `json:"agentEffort,omitempty"`
	Trusted       bool                  `json:"trusted"`
	Untrusted     string                `json:"untrusted,omitempty"`
	Changes       []string              `json:"changes,omitempty"`
	Resumed       bool                  `json:"resumed,omitempty"`
	Actions       Actions               `json:"actions,omitempty"`
	Program       *ProgramView          `json:"program,omitempty"`
	CheckedTools  []mcp.Tool            `json:"checkedTools,omitempty"`
	ToolsError    string                `json:"toolsError,omitempty"`
	Dependencies  []DependencyFacts     `json:"dependencies"`
	Warnings      []string              `json:"warnings,omitempty"`
}

type DependencyFacts struct {
	Name       string           `json:"name"`
	Called     string           `json:"called"`
	Off        bool             `json:"off,omitempty"`
	By         []string         `json:"by"`
	TrustedToo bool             `json:"trustedToo,omitempty"`
	App        *AppFacts        `json:"app,omitempty"`
	Permission *PermissionFacts `json:"permission,omitempty"`
	SignIn     *SignInFacts     `json:"signIn,omitempty"`
	Stream     *StreamFacts     `json:"stream,omitempty"`
	Plugin     *PluginFacts     `json:"plugin,omitempty"`
}

type AppFacts struct {
	Name          string             `json:"name"`
	Path          string             `json:"path,omitempty"`
	Description   string             `json:"description,omitempty"`
	Source        string             `json:"source,omitempty"`
	RunningScript *ExternalAppScript `json:"runningScript,omitempty"`
	Start         *ExternalAppScript `json:"start,omitempty"`
	Stop          *ExternalAppScript `json:"stop,omitempty"`
	Running       bool               `json:"running"`
	RunningText   string             `json:"runningText"`
	RunningError  string             `json:"runningError,omitempty"`
	Trusted       bool               `json:"trusted"`
	Untrusted     string             `json:"untrusted,omitempty"`
	Changes       []string           `json:"changes,omitempty"`
	Problem       string             `json:"problem,omitempty"`
	Fix           string             `json:"fix,omitempty"`
	Dependents    []DependentRow     `json:"dependents,omitempty"`
	HeldBy        []string           `json:"heldBy,omitempty"`
	ReopenFailed  string             `json:"reopenFailed,omitempty"`
	ReopenFix     string             `json:"reopenFix,omitempty"`
}

type PermissionFacts struct {
	Permission  string             `json:"permission"`
	Label       string             `json:"label"`
	State       permissions.Status `json:"state"`
	Where       string             `json:"where,omitempty"`
	SettingsURL string             `json:"settingsUrl,omitempty"`
	Fix         string             `json:"fix,omitempty"`
	Blocks      bool               `json:"blocks"`
	Shown       bool               `json:"shown"`
	StateText   string             `json:"stateText"`
	Dependents  []DependentRow     `json:"dependents,omitempty"`
}

type SignInFacts struct {
	Name       string         `json:"name"`
	Kind       string         `json:"kind,omitempty"`
	SignedIn   bool           `json:"signedIn"`
	Problem    string         `json:"problem,omitempty"`
	AccountOf  string         `json:"accountOf,omitempty"`
	Fix        string         `json:"fix"`
	Actions    Actions        `json:"actions,omitempty"`
	Dependents []DependentRow `json:"dependents,omitempty"`
}

type StreamFacts struct {
	Name         string                `json:"name"`
	Remote       string                `json:"remote,omitempty"`
	RemoteState  runstatus.RemoteState `json:"remoteState,omitempty"`
	Path         string                `json:"path,omitempty"`
	Description  string                `json:"description,omitempty"`
	Source       string                `json:"source,omitempty"`
	Mode         string                `json:"mode,omitempty"`
	Interval     string                `json:"interval,omitempty"`
	Timeout      string                `json:"timeout,omitempty"`
	Program      *ProgramView          `json:"program,omitempty"`
	Enabled      bool                  `json:"enabled"`
	Trusted      bool                  `json:"trusted"`
	Untrusted    string                `json:"untrusted,omitempty"`
	Problem      string                `json:"problem,omitempty"`
	Fix          string                `json:"fix,omitempty"`
	Changes      []string              `json:"changes,omitempty"`
	Dependents   []DependentRow        `json:"dependents,omitempty"`
	LastPollAt   *time.Time            `json:"lastPollAt,omitempty"`
	StartedAt    *time.Time            `json:"startedAt,omitempty"`
	LastEventAt  *time.Time            `json:"lastEventAt,omitempty"`
	Error        string                `json:"error,omitempty"`
	ErrorAt      *time.Time            `json:"errorAt,omitempty"`
	Dependencies []DependencyFacts     `json:"dependencies,omitempty"`
	Held         string                `json:"held,omitempty"`
	Actions      Actions               `json:"actions,omitempty"`
	Events       []StreamEventFacts    `json:"events,omitempty"`
	Hint         string                `json:"hint,omitempty"`
	ModeText     string                `json:"modeText,omitempty"`
	State        string                `json:"state,omitempty"`
	Summary      string                `json:"summary,omitempty"`
	Health       runstatus.Health      `json:"health,omitempty"`
	WontRun      string                `json:"wontRun,omitempty"`
}

type StreamEventFacts struct {
	Type  string   `json:"type"`
	Label string   `json:"label"`
	Hooks []string `json:"hooks"`
}

type PluginFacts struct {
	Name         string            `json:"name"`
	Kind         string            `json:"kind,omitempty"`
	Endpoint     string            `json:"endpoint,omitempty"`
	Description  string            `json:"description,omitempty"`
	AccountOf    string            `json:"accountOf,omitempty"`
	Dependencies []DependencyFacts `json:"dependencies,omitempty"`
	Dependents   []DependentRow    `json:"dependents,omitempty"`
}

type Action struct {
	Name    string   `json:"name"`
	Command []string `json:"command"`
	Review  bool     `json:"review,omitempty"`
}

type SetupStepFacts struct {
	Step     string   `json:"step"`
	Subject  string   `json:"subject,omitempty"`
	Section  string   `json:"section,omitempty"`
	Title    string   `json:"title"`
	Done     bool     `json:"done"`
	Optional bool     `json:"optional,omitempty"`
	Auto     bool     `json:"auto,omitempty"`
	Status   string   `json:"status"`
	Ask      string   `json:"ask,omitempty"`
	Prepare  string   `json:"prepare,omitempty"`
	SignIn   string   `json:"signIn,omitempty"`
	Setting  string   `json:"setting,omitempty"`
	Settings []string `json:"settings,omitempty"`
	Commands []string `json:"commands,omitempty"`
	Actions  Actions  `json:"actions,omitempty"`
}

type SetupFacts struct {
	Steps     []SetupStepFacts `json:"steps"`
	Done      bool             `json:"done"`
	Remaining int              `json:"remaining"`
}
