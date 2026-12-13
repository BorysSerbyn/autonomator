package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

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
	Untrusted     said.Text             `json:"untrusted,omitempty"`
	Changes       []string              `json:"changes,omitempty"`
	Resumed       bool                  `json:"resumed,omitempty"`
	Actions       Actions               `json:"actions,omitempty"`
	Program       *ProgramFacts         `json:"program,omitempty"`
	CheckedTools  []mcp.Tool            `json:"checkedTools,omitempty"`
	ToolsError    string                `json:"toolsError,omitempty"`
	Dependencies  []DependencyFacts     `json:"dependencies"`
	Warnings      []string              `json:"warnings,omitempty"`
}

type DependencyFacts struct {
	Name       string           `json:"name"`
	Called     string           `json:"called"`
	Off        bool             `json:"off,omitempty"`
	By         []said.Text      `json:"by"`
	TrustedToo bool             `json:"trustedToo,omitempty"`
	App        *AppFacts        `json:"app,omitempty"`
	Permission *PermissionFacts `json:"permission,omitempty"`
	SignIn     *SignInFacts     `json:"signIn,omitempty"`
	Stream     *StreamFacts     `json:"stream,omitempty"`
	Plugin     *PluginFacts     `json:"plugin,omitempty"`
}

type AppFacts struct {
	Name          string           `json:"name"`
	Path          string           `json:"path,omitempty"`
	Description   string           `json:"description,omitempty"`
	Source        string           `json:"source,omitempty"`
	RunningScript *ScriptFacts     `json:"runningScript,omitempty"`
	Start         *ScriptFacts     `json:"start,omitempty"`
	Stop          *ScriptFacts     `json:"stop,omitempty"`
	Running       bool             `json:"running"`
	RunningText   string           `json:"runningText"`
	RunningError  string           `json:"runningError,omitempty"`
	Trusted       bool             `json:"trusted"`
	Untrusted     said.Text        `json:"untrusted,omitempty"`
	Changes       []string         `json:"changes,omitempty"`
	Problem       said.Text        `json:"problem,omitempty"`
	Fix           said.Text        `json:"fix,omitempty"`
	Dependents    []DependentFacts `json:"dependents,omitempty"`
	HeldBy        []string         `json:"heldBy,omitempty"`
	ReopenFailed  said.Text        `json:"reopenFailed,omitempty"`
	ReopenFix     said.Text        `json:"reopenFix,omitempty"`
}

type PermissionFacts struct {
	Permission  string             `json:"permission"`
	Label       string             `json:"label"`
	State       permissions.Status `json:"state"`
	Where       string             `json:"where,omitempty"`
	SettingsURL string             `json:"settingsUrl,omitempty"`
	Fix         said.Text          `json:"fix,omitempty"`
	Blocks      bool               `json:"blocks"`
	Shown       bool               `json:"shown"`
	StateText   string             `json:"stateText"`
	Dependents  []DependentFacts   `json:"dependents,omitempty"`
}

type SignInFacts struct {
	Name       string           `json:"name"`
	Kind       string           `json:"kind,omitempty"`
	SignedIn   bool             `json:"signedIn"`
	Problem    string           `json:"problem,omitempty"`
	AccountOf  string           `json:"accountOf,omitempty"`
	Fix        said.Text        `json:"fix"`
	Actions    Actions          `json:"actions,omitempty"`
	Dependents []DependentFacts `json:"dependents,omitempty"`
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
	Program      *ProgramFacts         `json:"program,omitempty"`
	Enabled      bool                  `json:"enabled"`
	Trusted      bool                  `json:"trusted"`
	Untrusted    said.Text             `json:"untrusted,omitempty"`
	Problem      said.Text             `json:"problem,omitempty"`
	Fix          said.Text             `json:"fix,omitempty"`
	Changes      []string              `json:"changes,omitempty"`
	Dependents   []DependentFacts      `json:"dependents,omitempty"`
	LastPollAt   *time.Time            `json:"lastPollAt,omitempty"`
	StartedAt    *time.Time            `json:"startedAt,omitempty"`
	LastEventAt  *time.Time            `json:"lastEventAt,omitempty"`
	Error        string                `json:"error,omitempty"`
	ErrorAt      *time.Time            `json:"errorAt,omitempty"`
	Dependencies []DependencyFacts     `json:"dependencies,omitempty"`
	Held         string                `json:"held,omitempty"`
	Actions      Actions               `json:"actions,omitempty"`
	Events       []StreamEventFacts    `json:"events,omitempty"`
	Undeclared   bool                  `json:"undeclared,omitempty"`
	ModeText     string                `json:"modeText,omitempty"`
	State        string                `json:"state,omitempty"`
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
	Dependents   []DependentFacts  `json:"dependents,omitempty"`
}

type Action struct {
	Line    bool     `json:"-"`
	Name    string   `json:"name"`
	Of      string   `json:"of,omitempty"`
	Subject string   `json:"subject,omitempty"`
	Flags   []string `json:"flags,omitempty"`
	Review  bool     `json:"review,omitempty"`
}

type SetupStepFacts struct {
	Step     string    `json:"step"`
	Subject  string    `json:"subject,omitempty"`
	Section  string    `json:"section,omitempty"`
	Title    string    `json:"title"`
	Done     bool      `json:"done"`
	Optional bool      `json:"optional,omitempty"`
	Auto     bool      `json:"auto,omitempty"`
	Prepare  string    `json:"prepare,omitempty"`
	SignIn   string    `json:"signIn,omitempty"`
	Setting  string    `json:"setting,omitempty"`
	Settings []string  `json:"settings,omitempty"`
	Actions  Actions   `json:"actions,omitempty"`
	State    string    `json:"-"`
	Why      said.Text `json:"-"`
	Who      []string  `json:"-"`
	Names    []string  `json:"-"`
	Offered  int       `json:"-"`
	Label    string    `json:"-"`
	Fix      said.Text `json:"-"`
	When     string    `json:"-"`
	Trusted  bool      `json:"-"`
	Paused   bool      `json:"-"`
	Blocks   bool      `json:"-"`
	Openable bool      `json:"-"`
	Backend  string    `json:"-"`
	APIURL   string    `json:"-"`
	CLI      string    `json:"-"`
	Lists    string    `json:"-"`
}

type SetupFacts struct {
	Steps     []SetupStepFacts `json:"steps"`
	Done      bool             `json:"done"`
	Remaining int              `json:"remaining"`
}

type ProgramFacts struct {
	Executable string               `json:"executable"`
	Checksum   string               `json:"checksum,omitempty"`
	Args       []string             `json:"args"`
	Writes     bool                 `json:"writes"`
	Secrets    []ProgramSecretFacts `json:"secrets"`
}

type ProgramSecretFacts struct {
	Name   string `json:"name"`
	Env    string `json:"env"`
	Stored bool   `json:"stored"`
}

type DependentFacts struct {
	Name string `json:"name"`
	Off  bool   `json:"off,omitempty"`
}

type ScriptFacts struct {
	Path     string `json:"path"`
	Checksum string `json:"checksum,omitempty"`
}
