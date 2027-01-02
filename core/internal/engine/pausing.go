package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type pause struct {
	PastRate *said.Text `json:"pastRate,omitempty"`
}

type pausable interface {
	definedByFile
	pausing() *looper.Value[pause]
}

func (c *Client) SetEnabled(s fileStore, name string, on bool) (path string, err error) {
	done, err := asApplied(c, &turnedOn{Store: s.Name(), Name: name, On: on})
	return done.Path, err
}

type turnedOn struct {
	Store, Name string
	On          bool
	WithIt      []string
	Path        string
}

func (c *turnedOn) asks(g *graph) (askedChanges, error) {
	s := fileStoreNamed(c.Store)
	o := g.fromFileAt(s, c.Name)
	if o == nil {
		return nil, g.missing(s, c.Name)
	}
	if b := brokenOf(o); b != nil {
		return nil, *b
	}
	n, ok := o.(pausable)
	if !ok {
		return nil, said.Errorf("a %s isn't paused or resumed", said.NounOf(c.Store))
	}
	c.Path = o.says().Path()
	return append(g.turnsAll(c.WithIt, c.On), askedOf(n, turns(c.On))...), nil
}

func (g *graph) turnsAll(keys []string, on bool) (each askedChanges) {
	for _, key := range keys {
		if n, pauses := g.thingAt(key).(pausable); pauses {
			each = append(each, askedOf(n, turns(on))...)
		}
	}
	return each
}

func turns(on bool) looper.Change[pausable] {
	return func(w looper.Write, n pausable) error {
		var now *pause
		if !on {
			now = &pause{}
		}
		n.pausing().Store(w, now)
		return nil
	}
}
