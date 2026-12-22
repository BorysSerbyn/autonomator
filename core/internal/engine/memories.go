package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
)

func (a *App) memoryOwner(name string) error {
	if name == memory.Global {
		return nil
	}
	d, err := a.readAutomation(name)
	if err != nil || d.Prompt != nil {
		return err
	}
	return fmt.Errorf("%s is a program: only prompts have memories", name)
}

type memoriesAsked struct{ Hook string }

func (a *App) ListMemories(hook string) ([]memory.Memory, error) {
	return answered[[]memory.Memory](a, &memoriesAsked{hook})
}

func (q *memoriesAsked) answer(_ context.Context, g *graph) (any, error) {
	a, hook := g.app, q.Hook
	scopes, err := a.Memories().Scopes()
	if err != nil {
		return nil, err
	}
	if hook != "" {
		if _, err := a.readAutomation(hook); err == nil {
			if err := a.memoryOwner(hook); err != nil {
				return nil, err
			}
		}
		scopes = []string{hook}
	}
	all := []memory.Memory{}
	for _, s := range scopes {
		ms, err := a.Memories().List(s)
		if err != nil {
			return nil, err
		}
		all = append(all, ms...)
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
	err := g.app.memoryOwner(c.Hook)
	if err == nil {
		c.Done, err = g.app.Memories().AddWithin(c.Hook, c.Text, g.app.Settings().Int("memories.max-chars"))
	}
	return changed(), err
}

type memoryRemoved struct {
	ID   string
	Done memory.Memory
}

func (a *App) RemoveMemory(id string) (memory.Memory, error) {
	c, err := asApplied(a, &memoryRemoved{ID: id})
	return c.Done, err
}

func (c *memoryRemoved) apply(g *graph) (did effect, err error) {
	c.Done, err = g.app.Memories().Remove(c.ID)
	return changed(), err
}

type memoryEdited struct {
	ID, Text string
	Done     memory.Memory
}

func (a *App) EditMemory(id, text string) (memory.Memory, error) {
	c, err := asApplied(a, &memoryEdited{ID: id, Text: text})
	return c.Done, err
}

func (c *memoryEdited) apply(g *graph) (did effect, err error) {
	c.Done, err = g.app.Memories().Edit(c.ID, c.Text)
	return changed(), err
}

type memoriesReplaced struct {
	Hook  string
	Texts []string
}

func (a *App) ReplaceMemories(hook string, texts []string) error {
	return a.change(&memoriesReplaced{hook, texts})
}

func (c *memoriesReplaced) apply(g *graph) (effect, error) {
	return changed(), g.app.Memories().Replace(c.Hook, c.Texts)
}

type CompactOutput struct {
	Hook    string   `json:"routine,omitempty"`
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
	if err := a.memoryOwner(hook); err != nil {
		return CompactOutput{}, err
	}
	ms, err := a.Memories().List(hook)
	if err != nil {
		return CompactOutput{}, err
	}
	out := CompactOutput{Hook: hook, Before: []string{}, After: []string{}}
	for _, m := range ms {
		out.Before = append(out.Before, m.Text)
	}
	if len(ms) < 2 {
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
