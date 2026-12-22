package engine

import (
	"context"
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type configured struct {
	Settings settings.Values
	Remotes  map[string]*config.RemoteCore
	Plugins  []plugins.Plugin
}

type configuredAsked struct{}

func (*configuredAsked) answer(_ context.Context, g *graph) (any, error) {
	c := g.config().read()
	return configured{Settings: c.values, Remotes: c.remotes, Plugins: c.plugins}, nil
}

func (a *App) configured() (configured, error) {
	return answered[configured](a, &configuredAsked{})
}

func (a *App) ReadSettings() (settings.Values, error) {
	if a.graph != nil {
		return a.Settings(), nil
	}
	c, err := a.configured()
	return c.Settings, err
}

func (c configured) remote(name string) (config.RemoteCore, error) {
	r, ok := c.Remotes[name]
	if !ok {
		return config.RemoteCore{}, fmt.Errorf("no remote %q", name)
	}
	return *r, nil
}

func (a *App) pluginsOf(c configured) *plugins.Set {
	set := *a.Plugins
	set.Listed = func() []plugins.Plugin { return c.Plugins }
	return &set
}

func (a *App) ConnectPlugin(ctx context.Context, name string) (*mcp.Session, error) {
	c, err := a.configured()
	if err != nil {
		return nil, err
	}
	return a.pluginsOf(c).Connect(ctx, name)
}
