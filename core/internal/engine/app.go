package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/files"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type App struct {
	Layout  Layout
	Plugins *plugins.Set
	files   *files.Cache
	graph   *graph
}

func Load(path string, store secrets.Store) (*App, error) {
	layout := LayoutOf(path)
	return &App{Layout: layout, Plugins: plugins.New(store, path, layout.Plugins(), layout.Locks())}, nil
}

func (a *App) Memories() memory.Store {
	return memory.Store{Dir: a.Layout.Memories()}
}
