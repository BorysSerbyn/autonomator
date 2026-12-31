package engine

import (
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type App struct {
	Layout  Layout
	Plugins *plugins.Set
	graph   *graph
	pages   sync.Mutex
}

func NewApp(l Layout, store secrets.Store) *App { return &App{Layout: l, Plugins: l.plugins(store)} }

func (l Layout) plugins(store secrets.Store) *plugins.Set {
	return plugins.New(store, l.Locks(), programs.ReachesTheApp(l.absolute()))
}
