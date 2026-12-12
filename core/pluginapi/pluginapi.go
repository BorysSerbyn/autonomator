package pluginapi

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Plugin struct {
	Name         string
	Description  string
	Prepare      string
	Dependencies []Dependency

	External  *ServerSpec
	InProcess *InProcess
}

type Dependency struct {
	App        string   `json:"app,omitempty" desc:"App, Permission or Server is what it depends on: an app by its name, a\npermission the OS must allow, or another plugin by its name."`
	Permission string   `json:"permission,omitempty"`
	Server     string   `json:"server,omitempty"`
	TurnedOff  bool     `json:"off,omitempty" desc:"TurnedOff is true for an app it needs turned off (held closed) while a\nrun uses it."`
	Tools      []string `json:"tools,omitempty" desc:"Tools, when set, are the only tools that need it: a routine depends on\nit only when it's allowed one of them."`
}

func App(name string) Dependency { return Dependency{App: name} }

func Permission(name string) Dependency { return Dependency{Permission: name} }

func Server(name string) Dependency { return Dependency{Server: name} }

func (d Dependency) Off() Dependency {
	d.TurnedOff = true
	return d
}

func (d Dependency) ForTools(tools ...string) Dependency {
	d.Tools = tools
	return d
}

func Permissions(names []string) []Dependency {
	out := make([]Dependency, 0, len(names))
	for _, n := range names {
		out = append(out, Permission(n))
	}
	return out
}

type InProcess struct {
	Serve          func(h Host) (*sdk.Server, error)
	Secrets        []SecretSpec
	RoutineSection bool
	Dependencies   func(h Host) []Dependency
}

type SecretSpec struct {
	Name   string
	Prompt string
}

type Host interface {
	Connect(ctx context.Context, name string) (*sdk.ClientSession, error)
	ConnectApp(ctx context.Context) (*sdk.ClientSession, error)
	AppName() string
	Config(v any) error
	Secret(name string) (string, error)
	DataDir() (string, error)
	RoutineConfig(v any) error
	Run() Run
	Notify(n Notice) (id string, err error)
}

type Notice struct {
	Title, Body string
	URL         string
	Urgent      bool
	Acknowledge bool
}

type Run struct {
	Routine string
	ID      string
	Folder  string
}

type ServerSpec struct {
	Description string `yaml:"description,omitempty"`

	Command string            `yaml:"command,omitempty"`
	Args    []string          `yaml:"args,omitempty"`
	Dir     string            `yaml:"dir,omitempty"`
	Env     map[string]string `yaml:"env,omitempty"`
	Pairing string            `yaml:"pairing,omitempty"`

	URL         string            `yaml:"url,omitempty"`
	Transport   string            `yaml:"transport,omitempty"`
	Auth        string            `yaml:"auth,omitempty"`
	Headers     map[string]string `yaml:"headers,omitempty"`
	Scopes      []string          `yaml:"scopes,omitempty"`
	OAuthClient *OAuthClient      `yaml:"oauthClient,omitempty"`
}

type OAuthClient struct {
	ClientIDKey     string `yaml:"clientIdKey"`
	ClientSecretKey string `yaml:"clientSecretKey,omitempty"`
	RedirectPort    int    `yaml:"redirectPort"`
}

const (
	AuthOAuth   = "oauth"
	AuthHeaders = "headers"
	AuthNone    = "none"

	TransportStreamable = "streamable"
	TransportSSE        = "sse"
)
