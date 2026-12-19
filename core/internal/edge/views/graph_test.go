package views_test

import (
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestEveryKindIsDrawnWithATitleAndAnIcon(t *testing.T) {
	for _, kind := range runstatus.Kinds {
		s := views.StatusAt(&runstatus.Status{Nodes: []runstatus.Node{{Key: string(kind), Kind: kind}}}, runstatus.DetailGraph)
		if d := s.Nodes[0].Drawn; d == nil || d.Title == "" || d.Icon == "" {
			t.Errorf("%s is drawn as %+v", kind, d)
		}
	}
}
