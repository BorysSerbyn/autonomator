package cli

import (
	"regexp"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"
)

type group struct{ store engine.Store }

var (
	clockGroup = group{engine.Clocked}
	hookGroup  = group{engine.Hooks}
)

func (g group) name() string { return g.store.Name() }
func (g group) hook() bool   { return g.store == engine.Store(engine.Hooks) }

func (g group) find(a *engine.App, name string) (*engine.Hook, error) {
	return a.RunnableIn(g.store, name)
}

func (g group) all(a *engine.App) ([]*engine.Hook, []engine.Broken, error) {
	return a.RunnablesIn(g.store)
}

var clockWords = regexp.MustCompile(`\b(` + vocabulary.ClockTitle + `|` + vocabulary.ClockNoun + `)(s?)\b`)

func (g group) say(text string) string {
	if !g.hook() {
		return text
	}
	return clockWords.ReplaceAllStringFunc(text, func(w string) string {
		m := clockWords.FindStringSubmatch(w)
		return map[string]string{vocabulary.ClockTitle: vocabulary.EventTitle, vocabulary.ClockNoun: vocabulary.EventNoun}[m[1]] + m[2]
	})
}

func (g group) adapt(cmd *cobra.Command) *cobra.Command {
	cmd.Use, cmd.Short, cmd.Long, cmd.Example = g.say(cmd.Use), g.say(cmd.Short), g.say(cmd.Long), g.say(cmd.Example)
	return cmd
}
