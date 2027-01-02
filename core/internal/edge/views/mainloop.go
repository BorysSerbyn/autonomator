package views

import (
	"reflect"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/mainlooplayout"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const leastMainLoopWidth = 300

func DrawnForARoom(detail runstatus.Detail) func(*engine.StatusFacts) func(runstatus.FollowedAsked) *runstatus.Status {
	if detail == runstatus.DetailMainLoop {
		return mainLoopOnceForEachRoom()
	}
	return Following
}

func mainLoopOnceForEachRoom() func(*engine.StatusFacts) func(runstatus.FollowedAsked) *runstatus.Status {
	var drawn *runstatus.MainLoop
	return func(s *engine.StatusFacts) func(runstatus.FollowedAsked) *runstatus.Status {
		return func(asked runstatus.FollowedAsked) *runstatus.Status {
			asked.Width, asked.Height = max(leastMainLoopWidth, asked.Width), max(leastHeight, asked.Height)
			if drawn == nil || !reflect.DeepEqual(drawn.Asked, asked) {
				drawn = mainlooplayout.Draw(asked)
			}
			return &runstatus.Status{SchemaVersion: s.SchemaVersion, Nodes: []runstatus.Node{}, Graph: &runstatus.Graph{
				Width: float64(asked.Width), Height: drawn.Height[0], Legend: []runstatus.LegendGroup{}, Views: viewsWith(s.DevMode), MainLoop: drawn}}
		}
	}
}
