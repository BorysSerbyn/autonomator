package pluginapi

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Plugin struct {
	Name        string
	Description string
	Prepare     string
	Permissions []string
	Apps        []App

	External  *ServerSpec
	InProcess *InProcess
}

type App struct {
	Name  string   `json:"name"`
	Off   bool     `json:"off,omitempty"`
	Tools []string `json:"tools,omitempty" desc:"Tools, when set, are the only tools that need it."`
}

type InProcess struct {
	Serve          func(h Host) (*sdk.Server, error)
	Secrets        []SecretSpec
	RoutineSection bool
	Uses           func(h Host) []string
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
