package engine

import (
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type pause struct {
	PastRate *said.Text `json:"pastRate,omitempty"`
}

type pausable interface {
	statustree.Node
	pausing() *atomic.Pointer[pause]
}

func (a *App) SetEnabled(s Store, name string, on bool) (path string, err error) {
	c, err := asApplied(a, &turnedOn{Store: s.Name(), Name: name, On: on})
	return c.Path, err
}

type turnedOn struct {
	Store, Name string
	On          bool
	Path        string
}

func (c *turnedOn) apply(g *graph) (effect, error) {
	s := storeNamed(c.Store)
	x, err := g.app.find(s, c.Name)
	if err != nil {
		return effect{}, err
	}
	n, ok := g.at(s, c.Name).(pausable)
	if !ok {
		return effect{}, said.Errorf("a %s isn't paused or resumed", said.NounOf(c.Store))
	}
	c.Path = x.Path()
	if c.On {
		n.pausing().Store(nil)
	} else {
		n.pausing().Store(&pause{})
	}
	return changed(n), nil
}
