package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
)

type pluginsToConnect struct{}

func (*pluginsToConnect) answer(_ context.Context, g *graph) (any, error) {
	return g.pluginsListed(), nil
}

func (o *CommandsOwn) plugins() (*plugins.Set, error) {
	c, err := o.configured()
	if err != nil {
		return nil, err
	}
	list, err := answered[[]plugins.Plugin](o.Client, &pluginsToConnect{})
	if err != nil {
		return nil, err
	}
	set := o.Layout.plugins(o.secretsOf(c))
	set.Listed = func() []plugins.Plugin { return list }
	return set, nil
}

func (o *CommandsOwn) ConnectPlugin(ctx context.Context, name string) (*mcp.Session, error) {
	set, err := o.plugins()
	if err != nil {
		return nil, err
	}
	return set.Connect(ctx, name)
}

func (o *CommandsOwn) SignIns() (*signin.Set, error) {
	list, err := answered[[]signin.SignIn](o.Client, &signInsToStore{})
	if err != nil {
		return nil, err
	}
	readsSecrets := []statustree.Node{&backendNode{}}
	for _, x := range list {
		readsSecrets = append(readsSecrets, &SignIn{name: x.Name})
	}
	set, err := o.plugins()
	if err != nil {
		return nil, err
	}
	return &signin.Set{List: list, Plugins: set, Changed: func() { o.asksToCheck(readsSecrets...) }}, nil
}
