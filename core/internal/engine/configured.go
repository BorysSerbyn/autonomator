package engine

import (
	"context"
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type configured struct {
	Settings     settings.Values
	Remotes      map[string]*config.RemoteCore
	Plugins      []plugins.Plugin
	SecretsApart bool
}

type configuredAsked struct{}

func (*configuredAsked) answer(_ context.Context, g *graph) (any, error) {
	c := g.config().read()
	return configured{Settings: c.values, Remotes: c.remotes, Plugins: g.pluginsListed(), SecretsApart: !g.app.Layout.AtUsualPath()}, nil
}

func (c *Client) configured() (configured, error) {
	return answered[configured](c, &configuredAsked{})
}

func (c configured) remote(name string) (config.RemoteCore, error) {
	r, ok := c.Remotes[name]
	if !ok {
		return config.RemoteCore{}, fmt.Errorf("no remote %q", name)
	}
	return *r, nil
}

func (o *CommandsOwn) pluginsOf(c configured) *plugins.Set {
	set := o.Layout.plugins(o.secretsOf(c))
	set.Listed = func() []plugins.Plugin { return c.Plugins }
	return set
}

func (o *CommandsOwn) secretsOf(c configured) secrets.Store {
	if c.SecretsApart == o.Layout.AtUsualPath() {
		return o.Layout.secretStore(!c.SecretsApart)
	}
	return o.secrets
}

func (o *CommandsOwn) ConnectPlugin(ctx context.Context, name string) (*mcp.Session, error) {
	c, err := o.configured()
	if err != nil {
		return nil, err
	}
	return o.pluginsOf(c).Connect(ctx, name)
}
