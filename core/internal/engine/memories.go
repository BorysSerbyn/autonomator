package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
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
	for n := range installed[*automation](g) {
		if at := slices.IndexFunc(n.remembered(), func(text string) bool { return memory.Of(n.name, text).ID == id }); at >= 0 {
			return n, at, nil
		}
	}
	return nil, 0, said.Errorf("no memory %q (see `%s`)", id, said.Cmd("memory", "list"))
}

func (g *graph) remember(w looper.Write, n *automation, now memory.List) error {
	was, size, limit := n.remembered(), now.Size(), g.app.Settings().Int("memories.max-chars")
	if size > limit && size > was.Size() {
		return said.Errorf("that would make %d characters of memories for %s, past memories.max-chars (%d): compact them (`%s`) or remove some first",
			size, n.name, limit, said.CmdFor("memory", n.name, "compact"))
	}
	n.remember(w, now)
	return nil
}

type memoriesAsked struct{ Hook string }

func (c *Client) ListMemories(hook string) ([]memory.Memory, error) {
	return answered[[]memory.Memory](c, &memoriesAsked{hook})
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
	for n := range installed[*automation](g) {
		all = append(all, n.remembered().For(n.name)...)
	}
	return all, nil
}

type memoryAdded struct {
	Hook, Text string
	Done       memory.Memory
}

func (c *Client) AddMemory(hook, text string) (memory.Memory, error) {
	done, err := asApplied(c, &memoryAdded{Hook: hook, Text: text})
	return done.Done, err
}

func (c *memoryAdded) asks(g *graph) ([]*askedChange, error) {
	n, err := g.remembering(c.Hook)
	return asksOf(n, err, func(w looper.Write, n *automation) error {
		now, err := n.remembered().With(c.Text)
		if err != nil {
			return err
		}
		c.Done = memory.Of(n.name, now[len(now)-1])
		return g.remember(w, n, now)
	})
}

type memoryRemoved struct {
	ID   string
	Done memory.Memory
}

func (c *Client) RemoveMemory(id string) (memory.Memory, error) {
	done, err := asApplied(c, &memoryRemoved{ID: id})
	return done.Done, err
}

func (c *memoryRemoved) asks(g *graph) ([]*askedChange, error) {
	return g.asksToChangeMemory(c.ID, func(w looper.Write, n *automation, at int) error {
		c.Done = memory.Of(n.name, n.remembered()[at])
		return g.remember(w, n, n.remembered().Without(at))
	})
}

func (g *graph) asksToChangeMemory(id string, change func(w looper.Write, n *automation, at int) error) ([]*askedChange, error) {
	n, _, err := g.memoryWith(id)
	return asksOf(n, err, func(w looper.Write, n *automation) error {
		_, at, err := g.memoryWith(id)
		if err != nil {
			return err
		}
		return change(w, n, at)
	})
}

type memoryEdited struct {
	ID, Text string
	Done     memory.Memory
}

func (c *Client) EditMemory(id, text string) (memory.Memory, error) {
	done, err := asApplied(c, &memoryEdited{ID: id, Text: text})
	return done.Done, err
}

func (c *memoryEdited) asks(g *graph) ([]*askedChange, error) {
	return g.asksToChangeMemory(c.ID, func(w looper.Write, n *automation, at int) error {
		now, err := n.remembered().Changed(at, c.Text)
		if err != nil {
			return err
		}
		c.Done = memory.Of(n.name, now[at])
		return g.remember(w, n, now)
	})
}

type memoriesCompacted struct {
	Hook     string
	From, To []string
}

func (c *Client) SaveCompacted(hook string, from, to []string) error {
	return c.asks(&memoriesCompacted{hook, from, to})
}

func (c *memoriesCompacted) asks(g *graph) ([]*askedChange, error) {
	n, err := g.remembering(c.Hook)
	return asksOf(n, err, func(w looper.Write, n *automation) error {
		return g.remember(w, n, n.remembered().Compacted(c.From, c.To))
	})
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
	on, err := n.runsOn()
	if err != nil {
		return CompactOutput{}, err
	}
	backend, err := on.backend.New()
	if err != nil {
		return CompactOutput{}, err
	}
	ag := &llm.Agent{Connect: a.Plugins.Connect, Backend: backend}
	res, err := ag.Run(ctx, llm.Request{
		Name: "memory-compact", Source: compactPrompt, Origin: "memory compact", Model: on.Model, Effort: on.Effort,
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
