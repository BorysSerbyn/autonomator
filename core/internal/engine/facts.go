package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type FileFacts struct {
	Path        string `json:"path,omitempty"`
	Description string `json:"description,omitempty"`
}

func fileFacts(f installation.File) FileFacts {
	return FileFacts{Path: f.Path(), Description: f.Description()}
}

type HookFacts struct {
	runstatus.Entry
	FileFacts
	Node          runstatus.Node        `json:"node"`
	RemoteState   runstatus.RemoteState `json:"remoteState,omitempty"`
	Called        string                `json:"called"`
	Source        string                `json:"source,omitempty"`
	On            *automations.On       `json:"on,omitempty"`
	Expect        *automations.Expect   `json:"expect,omitempty"`
	PingURL       string                `json:"pingUrl,omitempty"`
	Batch         bool                  `json:"batch,omitempty"`
	Tools         []string              `json:"tools"`
	BuiltinTools  []string              `json:"builtinTools"`
	LLMProviders  *PromptProviders      `json:"llmProviders,omitempty"`
	Fixed         llm.Fixed             `json:"fixed,omitempty"`
	Schedule      string                `json:"schedule,omitempty"`
	Staleness     string                `json:"staleness,omitempty"`
	Timeout       string                `json:"timeout"`
	Rate          int                   `json:"rate,omitempty"`
	EachRun       string                `json:"eachRun,omitempty"`
	CatchUpWindow string                `json:"catchUpWindow,omitempty"`
	GapList       []runstatus.Gap       `json:"gapList,omitempty"`
	Folder        string                `json:"folder,omitempty"`
	Session       string                `json:"session"`
	Trusted       bool                  `json:"trusted"`
	Changes       []string              `json:"changes,omitempty"`
	Resumed       bool                  `json:"resumed,omitempty"`
	Actions       Offers                `json:"actions,omitempty"`
	Program       *ProgramFacts         `json:"program,omitempty"`
	CheckedTools  []mcp.Tool            `json:"checkedTools,omitempty"`
	ToolsError    string                `json:"toolsError,omitempty"`
	Dependencies  []DependencyFacts     `json:"dependencies"`
	Unmet         []said.Text           `json:"unmet,omitempty"`
	PausedBelow   []string              `json:"pausedBelow,omitempty"`
	Warnings      []string              `json:"warnings,omitempty"`
}

type PromptProviders struct {
	Own          bool             `json:"own"`
	InFile       bool             `json:"inFile"`
	UnusedModel  string           `json:"unusedModel,omitempty"`
	UnusedEffort string           `json:"unusedEffort,omitempty"`
	Each         []PromptProvider `json:"each"`
	Others       []OtherProvider  `json:"others"`
	Wrong        []SetupProblem   `json:"wrong,omitempty"`
}

type PromptProvider struct {
	Name         string           `json:"name"`
	Title        string           `json:"title"`
	Model        string           `json:"model,omitempty"`
	Exactly      string           `json:"exactly,omitempty"`
	Effort       string           `json:"effort,omitempty"`
	DefaultModel string           `json:"defaultModel,omitempty"`
	Efforts      []string         `json:"efforts"`
	NotSetUp     bool             `json:"notSetUp,omitempty"`
	Disabled     bool             `json:"disabled,omitempty"`
	Use          said.Text        `json:"use"`
	RunsOn       bool             `json:"runsOn,omitempty"`
	Health       runstatus.Health `json:"health"`
	Problems     []SetupProblem   `json:"problems,omitempty"`
	CantDo       []SetupProblem   `json:"cantDo,omitempty"`
}

type OtherProvider struct {
	Name     string `json:"name"`
	Title    string `json:"title"`
	Disabled bool   `json:"disabled,omitempty"`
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
	Automation *HookFacts       `json:"automation,omitempty"`
	Dataset    *DatasetFacts    `json:"dataset,omitempty"`
}

type AppFacts struct {
	FileFacts
	Name          string             `json:"name"`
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
	Actions    Offers             `json:"actions,omitempty"`
	Dependents []DependentFacts   `json:"dependents,omitempty"`
	stored     map[string]bool
}

type StreamFacts struct {
	Name        string                `json:"name"`
	Source      string                `json:"source,omitempty"`
	Unmet       []said.Text           `json:"unmet,omitempty"`
	Remote      string                `json:"remote,omitempty"`
	RemoteState runstatus.RemoteState `json:"remoteState,omitempty"`
	FileFacts
	Mode         string             `json:"mode,omitempty"`
	Interval     string             `json:"interval,omitempty"`
	Timeout      string             `json:"timeout,omitempty"`
	Program      *ProgramFacts      `json:"program,omitempty"`
	Enabled      bool               `json:"enabled"`
	Trusted      bool               `json:"trusted"`
	Changes      []string           `json:"changes,omitempty"`
	Node         runstatus.Node     `json:"node"`
	Problems     []runstatus.Reason `json:"problems,omitempty"`
	Dependents   []DependentFacts   `json:"dependents,omitempty"`
	LastPollAt   *time.Time         `json:"lastPollAt,omitempty"`
	StartedAt    *time.Time         `json:"startedAt,omitempty"`
	LastEventAt  *time.Time         `json:"lastEventAt,omitempty"`
	FailedAt     *time.Time         `json:"failedAt,omitempty"`
	Dependencies []DependencyFacts  `json:"dependencies,omitempty"`
	Held         string             `json:"held,omitempty"`
	Actions      Offers             `json:"actions,omitempty"`
	Events       []StreamEventFacts `json:"events,omitempty"`
	Undeclared   bool               `json:"undeclared,omitempty"`
}

type StreamEventFacts struct {
	Type  string   `json:"type"`
	Label string   `json:"label"`
	Hooks []string `json:"hooks"`
}

type PluginFacts struct {
	FileFacts
	Name         string             `json:"name"`
	Kind         string             `json:"kind,omitempty"`
	Endpoint     string             `json:"endpoint,omitempty"`
	Args         []string           `json:"args,omitempty"`
	Files        map[string]string  `json:"files,omitempty"`
	Secrets      []string           `json:"secrets,omitempty"`
	AccountOf    string             `json:"accountOf,omitempty"`
	Trusted      bool               `json:"trusted"`
	Changes      []string           `json:"changes,omitempty"`
	Problems     []runstatus.Reason `json:"problems,omitempty"`
	Tools        []mcp.Tool         `json:"tools,omitempty"`
	Warnings     []string           `json:"warnings,omitempty"`
	Dependencies []DependencyFacts  `json:"dependencies,omitempty"`
	Dependents   []DependentFacts   `json:"dependents,omitempty"`
}

type DatasetFacts struct {
	FileFacts
	Name       string             `json:"name"`
	Source     string             `json:"source,omitempty"`
	Version    int                `json:"version,omitempty"`
	Kinds      []datasets.Kind    `json:"kinds,omitempty"`
	Migrate    *ScriptFacts       `json:"migrate,omitempty"`
	Folder     string             `json:"folder,omitempty"`
	Trusted    bool               `json:"trusted"`
	Changes    []string           `json:"changes,omitempty"`
	Problems   []runstatus.Reason `json:"problems,omitempty"`
	Dependents []DependentFacts   `json:"dependents,omitempty"`
}

type PluginChecked struct {
	PluginFacts
	NeedsSignIn bool      `json:"needsSignIn,omitempty"`
	Problem     said.Text `json:"problem,omitempty"`
}

type Offer struct {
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

type SetupProblem struct {
	runstatus.Reason
	FixSaid said.Text    `json:"fixSaid"`
	Step    problem.Step `json:"step"`
}

type ToSetUp struct {
	Problems []SetupProblem `json:"problems"`
	Landing  string         `json:"landing,omitempty"`
}

type gathered struct {
	*notifications.File
	remotes []string
}

type AsOf[T any] struct {
	Is  T         `json:"is"`
	Day time.Time `json:"day"`
}

func asOf[T any](is T, day time.Time) *AsOf[T] { return &AsOf[T]{is, day} }

type Provider struct {
	Name, Path, Description    string
	Title, RunsOn, NoLimit     string
	Enabled, Experimental      bool
	URL, Model, App, KeepAlive string
	Context                    int
	TooSmallToAsk              bool
	Settings                   []settings.State
	Health                     runstatus.Health
	Checked                    bool
	Problems                   []SetupProblem
	UsedBy                     []string
	SignIn                     ProviderSignIn
	Models, Efforts, Apps      []string
	Usage                      *usage.Report
	served                     llm.Served
}

type ProviderSignIn struct {
	Own       bool
	NeedsKey  bool
	SignedOut bool
	Unknown   bool
	KeyStored bool
}

func (p Provider) To() api.Connection {
	return api.Connection{URL: p.URL, Model: p.Model, Context: p.Context, App: p.App, KeepAlive: p.KeepAlive}
}

type ProviderOffers struct {
	Each    []ProviderOffer
	Lacking []LacksAProvider
}

type LacksAProvider struct {
	Name    string
	Accepts []string
}

type ProviderOffer struct {
	Name, URL, App string
	NeedsKey       bool
	Title, About   string
	NoLimit        string
	Experimental   bool
	State          llm.State
	Served         llm.Served
	AppInstalled   bool
	NotInstalled   bool
	Added          []string
	NameProblem    string
	Settings       []settings.State
}

type ServerTried struct {
	NeedsKey        bool
	URL, Host, Name string
	Settings        []settings.State
	Added           []string
	NameProblem     string
	Served          llm.Served
}

func setupProblems(ps []problem.Problem) []SetupProblem {
	out := []SetupProblem{}
	for _, p := range ps {
		out = append(out, SetupProblem{Reason: p.Reason(), FixSaid: p.Fix, Step: p.Step})
	}
	return out
}
