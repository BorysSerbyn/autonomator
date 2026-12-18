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
	RemoteState   runstatus.RemoteState `json:"remoteState,omitempty"`
	Called        string                `json:"called"`
	Path          string                `json:"path"`
	Description   string                `json:"description,omitempty"`
	Source        string                `json:"source,omitempty"`
	On            *hooks.On             `json:"on,omitempty"`
	Batch         bool                  `json:"batch,omitempty"`
	Tools         []string              `json:"tools"`
	BuiltinTools  []string              `json:"builtinTools"`
	Plugins       map[string]any        `json:"plugins,omitempty"`
	Model         string                `json:"model,omitempty"`
	Schedule      string                `json:"schedule,omitempty"`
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
	Changes       []string              `json:"changes,omitempty"`
	Resumed       bool                  `json:"resumed,omitempty"`
	Actions       Actions               `json:"actions,omitempty"`
	Program       *ProgramFacts         `json:"program,omitempty"`
	CheckedTools  []mcp.Tool            `json:"checkedTools,omitempty"`
	ToolsError    string                `json:"toolsError,omitempty"`
	Dependencies  []DependencyFacts     `json:"dependencies"`
	Unmet         []said.Text           `json:"unmet,omitempty"`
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
	Name          string             `json:"name"`
	Path          string             `json:"path,omitempty"`
	Description   string             `json:"description,omitempty"`
	Source        string             `json:"source,omitempty"`
	RunningScript *ScriptFacts       `json:"runningScript,omitempty"`
	Start         *ScriptFacts       `json:"start,omitempty"`
	Stop          *ScriptFacts       `json:"stop,omitempty"`
	Running       bool               `json:"running"`
	RunningError  string             `json:"runningError,omitempty"`
	Trusted       bool               `json:"trusted"`
	Changes       []string           `json:"changes,omitempty"`
	Problems      []runstatus.Reason `json:"problems,omitempty"`
	Dependents    []DependentFacts   `json:"dependents,omitempty"`
	HeldBy        []string           `json:"heldBy,omitempty"`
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
	Problems    []runstatus.Reason `json:"problems,omitempty"`
	Dependents  []DependentFacts   `json:"dependents,omitempty"`
}

type SignInFacts struct {
	Name       string             `json:"name"`
	Kind       string             `json:"kind,omitempty"`
	SignedIn   bool               `json:"signedIn"`
	Unreadable string             `json:"unreadable,omitempty"`
	AccountOf  string             `json:"accountOf,omitempty"`
	Fix        said.Text          `json:"fix"`
	Problems   []runstatus.Reason `json:"problems,omitempty"`
	Actions    Actions            `json:"actions,omitempty"`
	Dependents []DependentFacts   `json:"dependents,omitempty"`
}

type StreamFacts struct {
	Name         string                `json:"name"`
	Unmet        []said.Text           `json:"unmet,omitempty"`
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
	Changes      []string              `json:"changes,omitempty"`
	Problems     []runstatus.Reason    `json:"problems,omitempty"`
	Dependents   []DependentFacts      `json:"dependents,omitempty"`
	LastPollAt   *time.Time            `json:"lastPollAt,omitempty"`
	StartedAt    *time.Time            `json:"startedAt,omitempty"`
	LastEventAt  *time.Time            `json:"lastEventAt,omitempty"`
	FailedAt     *time.Time            `json:"failedAt,omitempty"`
	Dependencies []DependencyFacts     `json:"dependencies,omitempty"`
	Held         string                `json:"held,omitempty"`
	Actions      Actions               `json:"actions,omitempty"`
	Events       []StreamEventFacts    `json:"events,omitempty"`
	Undeclared   bool                  `json:"undeclared,omitempty"`
	Health       runstatus.Health      `json:"health,omitempty"`
	Worst        string                `json:"worst,omitempty"`
}

type StreamEventFacts struct {
	Type  string   `json:"type"`
	Label string   `json:"label"`
	Hooks []string `json:"hooks"`
}

type PluginFacts struct {
	Name         string             `json:"name"`
	Kind         string             `json:"kind,omitempty"`
	Endpoint     string             `json:"endpoint,omitempty"`
	Description  string             `json:"description,omitempty"`
	AccountOf    string             `json:"accountOf,omitempty"`
	Problems     []runstatus.Reason `json:"problems,omitempty"`
	Tools        []mcp.Tool         `json:"tools,omitempty"`
	Warnings     []string           `json:"warnings,omitempty"`
	Dependencies []DependencyFacts  `json:"dependencies,omitempty"`
	Dependents   []DependentFacts   `json:"dependents,omitempty"`
}

type PluginChecked struct {
	PluginFacts
	NeedsSignIn bool      `json:"needsSignIn,omitempty"`
	Problem     said.Text `json:"problem,omitempty"`
}

type Action struct {
	Line    bool     `json:"line,omitempty"`
	Name    string   `json:"name"`
	Of      string   `json:"of,omitempty"`
	Subject string   `json:"subject,omitempty"`
	Flags   []string `json:"flags,omitempty"`
	Review  bool     `json:"review,omitempty"`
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
