package engine

import (
	"context"
	"fmt"
	"time"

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

type setupAsked struct{}

func (a *App) Setup() ([]SetupProblem, error) { return answered[[]SetupProblem](a, &setupAsked{}) }

func (*setupAsked) answer(_ context.Context, g *graph) (any, error) {
	out := []SetupProblem{}
	err := g.judged(time.Now(), false, func(t statustree.Tree) error {
		opens := map[problem.Thing]runstatus.Target{}
		for _, n := range t.Top.Below() {
			if x, ok := n.(*automation); ok {
				at := runstatus.Target{Hook: x.name, Section: x.def.Load().section}.Aimed("")
				for _, p := range statustree.PassedUp(x) {
					if _, seen := opens[p.On]; !seen {
						opens[p.On] = at
					}
				}
			}
		}
		for _, p := range statustree.ProblemsBelow(t.Top) {
			if !p.Setup {
				continue
			}
			why := p.Reason()
			if target, ok := opens[p.On]; ok {
				why.Target = target
			}
			out = append(out, SetupProblem{Reason: why, FixSaid: p.Fix})
		}
		return nil
	})
	return out, err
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
