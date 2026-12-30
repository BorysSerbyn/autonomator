package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type pause struct {
	PastRate *said.Text `json:"pastRate,omitempty"`
}

type pausable interface {
	statustree.Node
	pausing() *value[pause]
}

func (c *Client) SetEnabled(s Store, name string, on bool) (path string, err error) {
	done, err := asApplied(c, &turnedOn{Store: s.Name(), Name: name, On: on})
	return done.Path, err
}

type turnedOn struct {
	Store, Name string
	On          bool
	WithIt      []string
	Path        string
}

func (c *turnedOn) apply(g *graph) error {
	o, x, err := g.installationIn(storeNamed(c.Store), c.Name)
	if err != nil {
		return err
	}
	n, ok := o.(pausable)
	if !ok {
		return said.Errorf("a %s isn't paused or resumed", said.NounOf(c.Store))
	}
	turning := []pausable{n}
	for _, key := range c.WithIt {
		if n, pauses := g.exists.At(key).(pausable); pauses {
			turning = append(turning, n)
		}
	}
	c.Path = x.Path()
	var now *pause
	if !c.On {
		now = &pause{}
	}
	for _, n := range turning {
		n.pausing().Store(now)
	}
	return nil
}
