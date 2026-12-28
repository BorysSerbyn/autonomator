package engine

import (
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type SetupProblem struct {
	runstatus.Reason
	FixSaid said.Text `json:"fixSaid"`
}

func setupOf(g *graph) ([]SetupProblem, error) {
	is, err := g.statusNow()
	if err != nil {
		return nil, err
	}
	out, top, opens := []SetupProblem{}, is.whole.all.Status, map[problem.Thing]runstatus.Target{}
	for _, s := range top.Below {
		if x, ok := s.Of.(*automation); ok {
			at := runstatus.Target{Hook: x.name, Section: x.section()}.Aimed("")
			for _, p := range s.PassedUp() {
				if _, seen := opens[p.On]; !seen {
					opens[p.On] = at
				}
			}
		}
	}
	for _, p := range statustree.Reaching(top) {
		if !p.Setup {
			continue
		}
		why := p.Reason()
		if target, ok := opens[p.On]; ok {
			why.Target = target
		}
		out = append(out, SetupProblem{Reason: why, FixSaid: p.Fix})
	}
	return out, nil
}

func ChoiceLines(def settings.Setting, prefix, sep string) []string {
	width := 0
	for _, v := range def.Enum {
		width = max(width, len(v))
	}
	lines := make([]string, 0, len(def.Enum))
	for _, v := range def.Enum {
		help := def.EnumHelp[v]
		switch {
		case help == "":
			lines = append(lines, prefix+v)
		case sep == "  ":
			lines = append(lines, fmt.Sprintf("%s%-*s%s%s", prefix, width, v, sep, help))
		default:
			lines = append(lines, prefix+v+sep+help)
		}
	}
	return lines
}
