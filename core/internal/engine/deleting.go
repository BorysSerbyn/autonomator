package engine

import (
	"fmt"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Deleted struct {
	Path string
	Text said.Text
}

func (a *App) Delete(s Store, name string) (Deleted, error) {
	c, err := asApplied(a, &deleted{Store: s.Name(), Name: name})
	if err != nil {
		return Deleted{}, err
	}
	if len(c.Left) > 0 {
		err = fmt.Errorf("deleted %s, %s", c.Done.Path, strings.Join(c.Left, "; "))
	}
	return c.Done, err
}

type deleted struct {
	Store, Name string
	Done        Deleted
	Left        []string
}

func (c *deleted) apply(g *graph) (effect, error) {
	a, s := g.app, storeNamed(c.Store)
	o := g.at(s, c.Name)
	if o == nil {
		_, err := a.find(s, c.Name)
		return effect{}, err
	}
	for _, able := range deletable {
		if err := able(g, s, c.Name); err != nil {
			return effect{}, err
		}
	}
	c.Done = Deleted{Path: s.file(a.Layout, c.Name), Text: s.deleted(a, o)}
	if err := s.remove(a.Layout, c.Name); err != nil {
		return effect{}, err
	}
	did, err := g.forget(s, c.Name)
	if err != nil {
		c.Left = append(c.Left, fmt.Sprintf("but not all it kept: %v", err))
	}
	took, err := g.takeIn(takenIn{Names: []string{c.Name}})
	if err != nil {
		c.Left = append(c.Left, err.Error())
	}
	return did.and(took), nil
}

var deletable []func(g *graph, s Store, name string) error
