package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type SetupProblem struct {
	What, Fix said.Text
	Target    runstatus.Target
}

type setupAsked struct{}

func (a *App) Setup() ([]SetupProblem, error) { return answered[[]SetupProblem](a, &setupAsked{}) }

func (*setupAsked) answer(_ context.Context, g *graph) (any, error) {
	out := []SetupProblem{}
	err := g.judged(time.Now(), func(_ *runstatus.Status, top *appNode) error {
		opens := map[problem.Thing]runstatus.Target{}
		review := func(x *automation) {
			for _, p := range problemsBelow(x) {
				if _, seen := opens[p.On]; !seen {
					opens[p.On] = runstatus.Target{Hook: x.name, Section: x.def.Load().x.Section()}.Aimed("")
				}
			}
		}
		for _, n := range top.Below() {
			if x, ok := n.(*automation); ok {
				review(x)
			}
		}
		for _, x := range top.paused {
			review(x)
		}
		for _, p := range top.problems() {
			if !p.Setup {
				continue
			}
			target, ok := opens[p.On]
			if !ok {
				target = p.Target()
			}
			out = append(out, SetupProblem{What: p.What, Fix: p.Fix, Target: target})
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
