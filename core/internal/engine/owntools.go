package engine

import (
	"context"
	"slices"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

const (
	NotifyTool = "notify_me"

	toolKey       = "tool:"
	notifyToolKey = toolKey + NotifyTool
)

type ownTool struct {
	name, description string
	input             map[string]any
	annotations       *sdk.ToolAnnotations
	node              func() Dependency
	call              func(ctx context.Context, args map[string]any, tell func(Notification) error) (reply string, err error)
}

type ownTools []ownTool

var theAppsOwnTools ownTools

func (ts ownTools) offered() []llm.Tool { return ts.forRun(nil) }

func (ts ownTools) forRun(tell func(Notification) error) []llm.Tool {
	out := make([]llm.Tool, 0, len(ts))
	for _, t := range ts {
		lt := llm.Tool{Name: t.name, Description: t.description, InputSchema: t.input, Annotations: t.annotations}
		if tell != nil {
			lt.Call = func(ctx context.Context, args map[string]any) (*sdk.CallToolResult, error) {
				reply, err := t.call(ctx, args, tell)
				if err != nil {
					reply = err.Error()
				}
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: reply}}, IsError: err != nil}, nil
			}
		}
		out = append(out, lt)
	}
	return out
}

func (ts ownTools) needs(allowed []string) Dependencies {
	var ds Dependencies
	for _, t := range ts {
		if slices.Contains(allowed, t.name) {
			ds.Add(toolKey+t.name, false)
		}
	}
	return ds
}
