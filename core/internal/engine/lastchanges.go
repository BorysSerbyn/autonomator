package engine

import (
	"time"
)

func (g *graph) whatReachesThem() (names []string) {
	for _, e := range g.ends {
		names = append(names, e.reached.Name())
	}
	return names
}

type lastChanged struct {
	Evaluated time.Time `json:"evaluated"`
	Jobs      int64     `json:"jobs"`
}

func (g *graph) changedLast() (lastChanged, error) {
	return lastChanged{g.theApp().LastChanges().MovedAt(), g.queue.Changed()}, nil
}
