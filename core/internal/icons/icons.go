package icons

import "github.com/invopop/jsonschema"

var Names = []string{
	"home", "clock", "bolt", "wave", "gear", "key", "plug", "lock", "window", "server", "wrench", "circle", "eye",
	"sliders", "hand", "person", "arrow", "graph", "loop", "history", "bell", "checklist", "get", "gauge", "done", "play",
	"database", "pen", "steps", "layers", "globe", "turns", "hook", "hourglass", "rings",
}

func OnlyNamed(s *jsonschema.Schema, property string) {
	icon, ok := s.Properties.Get(property)
	if !ok {
		return
	}
	icon.Enum = nil
	for _, name := range Names {
		icon.Enum = append(icon.Enum, name)
	}
}
