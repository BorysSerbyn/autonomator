package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
)

type pause struct {
	PastRate *said.Text `json:"pastRate,omitempty"`
}

type pausable interface {
	definedByFile
	pausing() *state.Value[pause]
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

func (c *turnedOn) apply(w state.Write, g *graph) error {
	s := fileStoreNamed(c.Store)
	o := g.fromFileAt(s, c.Name)
	if o == nil {
		return g.missing(s, c.Name)
	}
	if b := brokenOf(o); b != nil {
		return *b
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
	c.Path = o.says().Path()
	var now *pause
	if !c.On {
		now = &pause{}
	}
	for _, n := range turning {
		n.pausing().Store(w, now)
	}
	return nil
}
