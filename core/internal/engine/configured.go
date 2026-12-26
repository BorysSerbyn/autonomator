package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type configured struct {
	Settings     settings.Values
	SecretsApart bool
}

type configuredAsked struct{}

func (*configuredAsked) answer(_ context.Context, g *graph) (any, error) {
	c := g.config().read()
	return configured{Settings: c.values, SecretsApart: !g.app.Layout.AtUsualPath()}, nil
}

func (c *Client) configured() (configured, error) {
	return answered[configured](c, &configuredAsked{})
}

func (o *CommandsOwn) secretsOf(c configured) secrets.Store {
	if c.SecretsApart == o.Layout.AtUsualPath() {
		return o.Layout.secretStore(!c.SecretsApart)
	}
	return o.secrets
}
