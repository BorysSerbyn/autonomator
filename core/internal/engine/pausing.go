package engine

import "github.com/BorysSerbyn/autonomator/core/internal/said"

type pause struct {
	PastRate *said.Text `json:"pastRate,omitempty"`
}

type pausable interface {
	definedByFile
	pausing() *value[pause]
}

func (c *Client) SetEnabled(s fileStore, name string, on bool) (path string, err error) {
	done, err := asApplied(c, &turnedOn{Store: s.Name(), Name: name, On: on})
	if err == nil {
		c.asksToCheck()
	}
	return done.Path, err
}

type turnedOn struct {
	Store, Name string
	On          bool
	Path        string
}

func (c *turnedOn) apply(g *graph) error {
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
	c.Path = o.says().Path()
	var now *pause
	if !c.On {
		now = &pause{}
	}
	n.pausing().Store(now)
	return nil
}
