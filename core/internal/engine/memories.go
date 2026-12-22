package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (g *graph) remembering(name string) (*automation, error) {
	d, err := g.app.readAutomation(name)
	if err != nil {
		return nil, err
	}
	if d.Prompt == nil {
		return nil, fmt.Errorf("%s is a program: only prompts have memories", name)
	}
	return g.automation(name), nil
}

func (g *graph) memoryWith(id string) (n *automation, at int, err error) {
	for _, n := range installed[*automation](g) {
		if at := slices.IndexFunc(n.remembered(), func(text string) bool { return memory.Of(n.name, text).ID == id }); at >= 0 {
			return n, at, nil
		}
	}
	return nil, 0, said.Errorf("no memory %q (see `%s`)", id, said.Cmd("memory", "list"))
}

func (g *graph) remember(n *automation, now memory.List) (effect, error) {
	was, size, limit := n.remembered(), now.Size(), g.app.Settings().Int("memories.max-chars")
	if size > limit && size > was.Size() {
		return effect{}, said.Errorf("that would make %d characters of memories for %s, past memories.max-chars (%d): compact them (`%s`) or remove some first",
			size, n.name, limit, said.CmdFor("memory", n.name, "compact"))
	}
	return n.remember(now), nil
}

type memoriesAsked struct{ Hook string }

func (a *App) ListMemories(hook string) ([]memory.Memory, error) {
	return answered[[]memory.Memory](a, &memoriesAsked{hook})
}

func (q *memoriesAsked) answer(_ context.Context, g *graph) (any, error) {
	if q.Hook != "" {
		n, err := g.remembering(q.Hook)
		if err != nil {
			return nil, err
		}
		return n.remembered().For(q.Hook), nil
	}
	all := []memory.Memory{}
	for _, n := range installed[*automation](g) {
		all = append(all, n.remembered().For(n.name)...)
	}
	return all, nil
}

type memoryAdded struct {
	Hook, Text string
	Done       memory.Memory
}

func (a *App) AddMemory(hook, text string) (memory.Memory, error) {
	c, err := asApplied(a, &memoryAdded{Hook: hook, Text: text})
	return c.Done, err
}

func (c *memoryAdded) apply(g *graph) (effect, error) {
	n, err := g.remembering(c.Hook)
	if err != nil {
		return effect{}, err
	}
	now, err := n.remembered().With(c.Text)
	if err != nil {
		return effect{}, err
	}
	c.Done = memory.Of(n.name, now[len(now)-1])
	return g.remember(n, now)
}

type memoryRemoved struct {
	ID   string
	Done memory.Memory
}

func (a *App) RemoveMemory(id string) (memory.Memory, error) {
	c, err := asApplied(a, &memoryRemoved{ID: id})
	return c.Done, err
}

func (c *memoryRemoved) apply(g *graph) (effect, error) {
	n, at, err := g.memoryWith(c.ID)
	if err != nil {
		return effect{}, err
	}
	c.Done = memory.Of(n.name, n.remembered()[at])
	return g.remember(n, n.remembered().Without(at))
}

type memoryEdited struct {
	ID, Text string
	Done     memory.Memory
}

func (a *App) EditMemory(id, text string) (memory.Memory, error) {
	c, err := asApplied(a, &memoryEdited{ID: id, Text: text})
	return c.Done, err
}

func (c *memoryEdited) apply(g *graph) (effect, error) {
	n, at, err := g.memoryWith(c.ID)
	if err != nil {
		return effect{}, err
	}
	now, err := n.remembered().Changed(at, c.Text)
	if err != nil {
		return effect{}, err
	}
	c.Done = memory.Of(n.name, now[at])
	return g.remember(n, now)
}

type memoriesReplaced struct {
	Hook          string
	Before, After []string
}

func (a *App) ReplaceMemories(hook string, before, after []string) error {
	return a.change(&memoriesReplaced{hook, before, after})
}

func (c *memoriesReplaced) apply(g *graph) (effect, error) {
	n, err := g.remembering(c.Hook)
	if err != nil {
		return effect{}, err
	}
	if !slices.Equal(n.remembered(), c.Before) {
		return effect{}, fmt.Errorf("%s's memories changed meanwhile, so these aren't saved: try again", c.Hook)
	}
	return g.remember(n, memory.Cleaned(c.After))
}

type CompactOutput struct {
	Hook    string   `json:"routine"`
	Before  []string `json:"before"`
	After   []string `json:"after"`
	Applied bool     `json:"applied"`
}

const compactPrompt = `---
output:
  schema:
    memories(array): string
---
{{role "system"}}
You tidy up a list of things a person asked to be remembered.
Merge duplicates and near-duplicates into one, and drop any that a later one
contradicts or replaces (later ones are newer). Keep everything else, in the
person's own words; don't add, generalise or explain anything.
{{role "user"}}
{{#each memories}}
- {{this}}
{{/each}}`

func (a *App) compacted(ctx context.Context, hook string) (CompactOutput, error) {
	n, err := a.graph.remembering(hook)
	if err != nil {
		return CompactOutput{}, err
	}
	out := CompactOutput{Hook: hook, Before: append([]string{}, n.remembered()...)}
	if len(out.Before) < 2 {
		out.After = out.Before
		return out, nil
	}
	b, err := a.Backend()
	if err != nil {
		return CompactOutput{}, err
	}
	backend, err := b.New()
	if err != nil {
		return CompactOutput{}, err
	}
	ag := &llm.Agent{Connect: a.Plugins.Connect, Backend: backend}
	res, err := ag.Run(ctx, llm.Request{
		Name: "memory-compact", Source: compactPrompt, Origin: "memory compact",
		Input: map[string]any{"memories": out.Before},
	})
	if err != nil {
		return CompactOutput{}, fmt.Errorf("compacting: %w", err)
	}
	if out.After, err = compactedList(res.Output); err != nil {
		return CompactOutput{}, err
	}
	return out, nil
}

func compactedList(output any) ([]string, error) {
	m, _ := output.(map[string]any)
	list, ok := m["memories"].([]any)
	if !ok {
		return nil, errors.New("compacting: the model returned no list of memories")
	}
	out := []string{}
	for _, v := range list {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	if len(out) == 0 {
		return nil, errors.New("compacting: the model returned no memories; nothing saved")
	}
	return out, nil
}
