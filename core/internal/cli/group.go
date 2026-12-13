package cli

import (
	"regexp"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

type group struct{ store engine.Store }

var (
	routineGroup = group{engine.Routines}
	hookGroup    = group{engine.Hooks}
)

func (g group) name() string { return g.store.Name() }
func (g group) noun() string { return g.store.Noun() }
func (g group) hook() bool   { return g.store == engine.Store(engine.Hooks) }

func (g group) find(a *engine.App, name string) (*engine.Hook, error) {
	return a.RunnableIn(g.store, name)
}

func (g group) all(a *engine.App) ([]*engine.Hook, []engine.Broken, error) {
	return a.RunnablesIn(g.store)
}

var routineWords = regexp.MustCompile(`\b([Rr])outine(s?)\b`)

func (g group) say(text string) string {
	if !g.hook() {
		return text
	}
	return routineWords.ReplaceAllStringFunc(text, func(w string) string {
		m := routineWords.FindStringSubmatch(w)
		return map[string]string{"R": "H", "r": "h"}[m[1]] + "ook" + m[2]
	})
}

func (g group) adapt(cmd *cobra.Command) *cobra.Command {
	cmd.Use, cmd.Short, cmd.Long, cmd.Example = g.say(cmd.Use), g.say(cmd.Short), g.say(cmd.Long), g.say(cmd.Example)
	return cmd
}
