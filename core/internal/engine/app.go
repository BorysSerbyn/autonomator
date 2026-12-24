package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type App struct {
	Layout   Layout
	Plugins  *plugins.Set
	graph    *graph
	serveMCP func() error
}

func Load(path string, store secrets.Store) (*App, error) {
	layout := LayoutOf(path)
	return &App{Layout: layout, Plugins: plugins.New(store, path, layout.Plugins(), layout.Locks())}, nil
}
