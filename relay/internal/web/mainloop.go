package web

import (
	"net/http"

	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

const (
	mainLoopDetail = "main-loop"
	mainLoopFoot   = 50
)

type mainLoopDrawn struct {
	*wire.RunStatusMainLoop
	Status coreLight `json:"status"`
}

type coreLight struct {
	Colour string   `json:"colour"`
	Pulses bool     `json:"pulses"`
	Says   []string `json:"says"`
}

func lightOf(c keeper.Core) coreLight {
	is := view(c)
	light := coreLight{Colour: map[string]string{"ok": "green", "attention": "yellow", "none": "grey"}[is.Health], Pulses: is.Running}
	if light.Colour == "" {
		light.Colour = "red"
	}
	if !is.Away() {
		for _, why := range is.Reasons {
			light.Says = append(light.Says, why.Text)
		}
	}
	if len(light.Says) == 0 {
		light.Says = []string{is.Summary}
	}
	return light
}

func (s *Server) light(w http.ResponseWriter, r *http.Request) {
	if c, ok := s.Cores.Core(r.PathValue("name")); ok {
		answer(w, lightOf(c))
	} else {
		notFound(w, "core")
	}
}
