package engine

import (
	"context"
	"slices"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

type ownTool struct {
	name, description string
	input             map[string]any
	annotations       *sdk.ToolAnnotations
	permission        string
	call              func(ctx context.Context, args map[string]any, submit func(Changes) error) (reply string, err error)
}

type ownTools []ownTool

var theAppsOwnTools ownTools

func (ts ownTools) offered() []llm.Tool { return ts.forRun(nil) }

func (ts ownTools) forRun(submit func(Changes) error) []llm.Tool {
	out := make([]llm.Tool, 0, len(ts))
	for _, t := range ts {
		lt := llm.Tool{Name: t.name, Description: t.description, InputSchema: t.input, Annotations: t.annotations}
		if submit != nil {
			lt.Call = func(ctx context.Context, args map[string]any) (*sdk.CallToolResult, error) {
				reply, err := t.call(ctx, args, submit)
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
		if t.permission != "" && slices.Contains(allowed, t.name) {
			ds.Add(&Permission{id: t.permission}, false)
		}
	}
	return ds
}
