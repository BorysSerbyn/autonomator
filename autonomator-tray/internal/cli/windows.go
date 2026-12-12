package cli

import "time"

func (c CLI) Setup() (SetupOutput, error) {
	var out SetupOutput
	return out, c.call(&out, "setup")
}

func (c CLI) Templates() ([]TemplateInfo, error) {
	var out []TemplateInfo
	return out, c.call(&out, "templates", "list")
}

type Value struct{ Name, Value string }

func (c CLI) InstallTemplate(id string, values []Value) error {
	args := []string{"templates", "install", id}
	for _, v := range values {
		args = append(args, "--set", v.Name+"="+v.Value)
	}
	var out map[string]any
	return c.call(&out, args...)
}

func (c CLI) AppSettings() ([]Setting, error) {
	var out []Setting
	return out, c.call(&out, "settings", "list", "--scope", "app")
}

func (c CLI) SetSetting(key, text string) (Setting, error) {
	var out Setting
	return out, c.call(&out, "settings", "set", key, text)
}

func (c CLI) ResetSetting(key string) (Setting, error) {
	var out Setting
	return out, c.call(&out, "settings", "reset", key)
}

func (c CLI) SignIn(server string, kind ...string) error {
	args := []string{"auth", "login", server, "--browser"}
	for _, k := range kind {
		args = append(args, "--kind", k)
	}
	_, err := c.exec(0, args)
	return err
}

type SignInDependency struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

func (c CLI) TrustCheck(routine string) (TrustOutput, error) {
	var out TrustOutput
	return out, c.call(&out, "routines", "trust", routine, "--check")
}

func (c CLI) TurnOn(routine string) error {
	var out TrustOutput
	return c.call(&out, "routines", "trust", routine, "--yes", "--resume")
}

func (c CLI) ConnectClaudeCode() error {
	var out map[string]any
	return c.call(&out, "mcp", "connect")
}

func (c CLI) InstallStatusLine() error {
	var out map[string]any
	return c.call(&out, "usage", "statusline", "install")
}

func (c CLI) OpenApp(app string) error {
	var out map[string]any
	return c.call(&out, "apps", "open", app)
}

func (c CLI) Usage() (Report, error) {
	var out Report
	return out, c.call(&out, "usage")
}

func (c CLI) LoginItems() (LoginItems, error) {
	var out LoginItems
	return out, c.call(&out, "login-items", "status")
}

func (c CLI) SetStartAtLogin(on bool) (LoginItems, error) {
	verb := "disable"
	if on {
		verb = "enable"
	}
	var out LoginItems
	return out, c.call(&out, "login-items", verb)
}

type SetupOutput struct {
	Steps     []SetupStep `json:"steps"`
	Done      bool        `json:"done"`
	Remaining int         `json:"remaining"`
}

type SetupStep struct {
	Step     string   `json:"step"`
	Subject  string   `json:"subject,omitempty"`
	Title    string   `json:"title"`
	Done     bool     `json:"done"`
	Optional bool     `json:"optional,omitempty"`
	Auto     bool     `json:"auto,omitempty"`
	Status   string   `json:"status"`
	Ask      string   `json:"ask,omitempty"`
	Setting  string   `json:"setting,omitempty"`
	Settings []string `json:"settings,omitempty"`
	SignIn   string   `json:"signIn,omitempty"`
	Prepare  string   `json:"prepare,omitempty"`
}

type TemplateInfo struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Project     string          `json:"project,omitempty"`
	Installed   bool            `json:"installed"`
	Params      []Param         `json:"params,omitempty"`
	WithStream  *TemplateStream `json:"withStream,omitempty"`
}

type TemplateStream struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
}

type Param struct {
	Name        string   `json:"name"`
	Required    bool     `json:"required"`
	DefaultText string   `json:"defaultText,omitempty"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
}

type Setting struct {
	Key            string            `json:"key"`
	Type           string            `json:"type"`
	Description    string            `json:"description"`
	ValueText      string            `json:"valueText"`
	DefaultText    string            `json:"defaultText"`
	IsDefault      bool              `json:"isDefault"`
	Enum           []string          `json:"enum,omitempty"`
	EnumHelp       map[string]string `json:"enumHelp,omitempty"`
	Unit           string            `json:"unit,omitempty"`
	Inactive       string            `json:"inactive,omitempty"`
	NotImplemented bool              `json:"notImplemented,omitempty"`
}

type TrustOutput struct {
	Routine     string                 `json:"routine"`
	Surface     Surface                `json:"surface"`
	Program     *ProgramInfo           `json:"program,omitempty"`
	Changes     []string               `json:"changes"`
	Trusted     bool                   `json:"trusted"`
	Tools       []CheckedTool          `json:"tools,omitempty"`
	ToolsError  string                 `json:"toolsError,omitempty"`
	Hook        bool                   `json:"hook,omitempty"`
	Trigger     *Trigger               `json:"trigger,omitempty"`
	Stream      *StreamTrust           `json:"stream,omitempty"`
	Also        []string               `json:"also,omitempty"`
	AlsoApps    []AppTrust             `json:"alsoApps,omitempty"`
	Warnings    []string               `json:"warnings,omitempty"`
	SignIns     []SignInDependency     `json:"signIns,omitempty"`
	Permissions []PermissionDependency `json:"permissions,omitempty"`
}

type PermissionDependency struct {
	Permission  string   `json:"permission"`
	Label       string   `json:"label"`
	State       string   `json:"state"`
	By          []Source `json:"by"`
	Where       string   `json:"where,omitempty"`
	SettingsURL string   `json:"settingsUrl,omitempty"`
}

type Source struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type AppTrust struct {
	App     string    `json:"app"`
	Running AppScript `json:"running"`
	Start   AppScript `json:"start"`
	Stop    AppScript `json:"stop"`
	Changes []string  `json:"changes"`
}

type AppScript struct {
	Path     string `json:"path"`
	Checksum string `json:"checksum"`
}

func (t TrustOutput) NeedsTrust() bool { return !t.Trusted || len(t.Also) > 0 }

func (t TrustOutput) StreamToTrust() *StreamTrust {
	if t.Stream == nil || !t.Stream.TrustedToo {
		return nil
	}
	return t.Stream
}

func (t TrustOutput) MissingStream() *StreamTrust {
	if t.Stream == nil || t.Stream.Trusted || t.Stream.TrustedToo {
		return nil
	}
	return t.Stream
}

func (t TrustOutput) ConfirmTitle() string {
	if t.NeedsTrust() {
		return "Trust and Turn On"
	}
	return "Turn On"
}

type Trigger struct {
	Stream string `json:"stream"`
	Type   string `json:"type,omitempty"`
	Batch  bool   `json:"batch,omitempty"`
}

type StreamTrust struct {
	Name        string        `json:"name"`
	Trusted     bool          `json:"trusted"`
	TrustedToo  bool          `json:"trustedToo,omitempty"`
	Untrusted   string        `json:"untrusted,omitempty"`
	Description string        `json:"description,omitempty"`
	Mode        string        `json:"mode,omitempty"`
	Program     *ProgramInfo  `json:"program,omitempty"`
	Events      []StreamEvent `json:"events,omitempty"`
	Changes     []string      `json:"changes,omitempty"`
}

type Surface struct {
	Servers      []string `json:"servers"`
	Tools        []string `json:"tools"`
	BuiltinTools []string `json:"builtinTools,omitempty"`
	Folder       string   `json:"folder,omitempty"`
}

type CheckedTool struct {
	Name     string `json:"name"`
	ReadOnly bool   `json:"readOnly"`
}

type Report struct {
	Kind         string        `json:"kind"`
	Windows      []UsageWindow `json:"windows"`
	Over         bool          `json:"over"`
	Reason       string        `json:"reason,omitempty"`
	LimitPercent *float64      `json:"limitPercent,omitempty"`
	Models       []ModelUsage  `json:"models,omitempty"`
	FetchedAt    *time.Time    `json:"fetchedAt,omitempty"`
	RecordedAt   *time.Time    `json:"recordedAt,omitempty"`
	ReadError    string        `json:"readError,omitempty"`
}

type UsageWindow struct {
	Name        string     `json:"name"`
	Length      string     `json:"length"`
	Over        bool       `json:"over"`
	UsedPercent *float64   `json:"usedPercent,omitempty"`
	ResetsAt    *time.Time `json:"resetsAt,omitempty"`
	SpentUSD    *float64   `json:"spentUsd,omitempty"`
	BudgetUSD   *float64   `json:"budgetUsd,omitempty"`
}

type ModelUsage struct {
	Model       string    `json:"model"`
	UsedPercent float64   `json:"usedPercent"`
	ResetsAt    time.Time `json:"resetsAt"`
}

type LoginItems struct {
	Installed bool `json:"installed"`
	Enabled   bool `json:"enabled"`
}
