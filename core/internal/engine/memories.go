package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func (a *App) MemoryScope(routine string) (string, error) {
	if routine == "" {
		return memory.Global, nil
	}
	if err := a.memoryOwner(routine); err != nil {
		return "", err
	}
	return routine, nil
}

func (a *App) memoryOwner(name string) error {
	if h, err := a.FindHook(name); err == nil {
		if h.Kind() == KindLLM {
			return nil
		}
		return fmt.Errorf("%s is a program hook: only prompts have memories", name)
	}
	_, _, err := a.Routine(name, "memories")
	return err
}

func MemoryScopeName(scope string) string {
	if scope == memory.Global {
		return "every routine"
	}
	return scope
}

func (a *App) ListMemories(routine string) ([]memory.Memory, error) {
	scopes, err := a.Memories().Scopes()
	if err != nil {
		return nil, err
	}
	if routine != "" {
		_, routineErr := a.Find(routine)
		_, hookErr := a.FindHook(routine)
		if routineErr == nil || hookErr == nil {
			if err := a.memoryOwner(routine); err != nil {
				return nil, err
			}
		}
		scopes = []string{routine}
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

func (a *App) AddMemory(scope, text string) (memory.Memory, error) {
	ms, err := a.Memories().List(scope)
	if err != nil {
		return memory.Memory{}, err
	}
	vals, err := a.Settings()
	if err != nil {
		return memory.Memory{}, err
	}
	if size, limit := memory.Size(ms)+len(text), vals.Int("memories.max-chars"); size > limit {
		return memory.Memory{}, fmt.Errorf("that would make %d characters of memories for %s, past memories.max-chars (%d): "+
			"compact them (`"+product.Command+" memory compact%s`) or remove some first",
			size, MemoryScopeName(scope), limit, routineArg(scope))
	}
	return a.Memories().Add(scope, text)
}

func routineArg(scope string) string {
	if scope == memory.Global {
		return ""
	}
	return " --routine " + scope
}

type CompactOutput struct {
	Routine string   `json:"routine,omitempty"`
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
You tidy up a list of things a person asked their automations to remember.
Merge duplicates and near-duplicates into one, and drop any that a later one
contradicts or replaces (later ones are newer). Keep everything else, in the
person's own words; don't add, generalise or explain anything.
{{role "user"}}
{{#each memories}}
- {{this}}
{{/each}}`

func (a *App) CompactMemories(ctx context.Context, scope string) (CompactOutput, error) {
	ms, err := a.Memories().List(scope)
	if err != nil {
		return CompactOutput{}, err
	}
	out := CompactOutput{Routine: scope, Before: []string{}, After: []string{}}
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
	if out.After, err = compacted(res.Output); err != nil {
		return CompactOutput{}, err
	}
	return out, nil
}

func compacted(output any) ([]string, error) {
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
