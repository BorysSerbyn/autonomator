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

func (c *Client) SetEnabled(s Store, name string, on bool) (path string, err error) {
	done, err := asApplied(c, &turnedOn{Store: s.Name(), Name: name, On: on})
	return done.Path, err
}

type turnedOn struct {
	Store, Name string
	On          bool
	Path        string
}

func (c *turnedOn) apply(g *graph) (effect, error) {
	o, x, err := g.installationIn(storeNamed(c.Store), c.Name)
	if err != nil {
		return effect{}, err
	}
	n, ok := o.(pausable)
	if !ok {
		return effect{}, said.Errorf("a %s isn't paused or resumed", said.NounOf(c.Store))
	}
	c.Path = x.Path()
	var now *pause
	if !c.On {
		now = &pause{}
	}
	if same(n.pausing().Swap(now), now) {
		return effect{}, nil
	}
	return changed(n), nil
}
