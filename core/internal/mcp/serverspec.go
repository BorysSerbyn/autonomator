package mcp

import sdk "github.com/modelcontextprotocol/go-sdk/mcp"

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

func ResultText(res *sdk.CallToolResult) string {
	for _, c := range res.Content {
		if t, ok := c.(*sdk.TextContent); ok {
			return t.Text
		}
	}
	return ""
}
