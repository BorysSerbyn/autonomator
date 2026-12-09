package api

import (
	"context"
	"errors"
	"strings"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
)

// script, testAgent and testAgentReading are the llm
// package's test fixture (a fake model, and a chat plugin), for this
// package's tests.

// script is a fake model: it calls the job's tools in order, then stops.
type script []struct {
	tool string
	args map[string]any
}

func (script) Name() string { return "script" }

func (s script) Run(ctx context.Context, j llm.Job) (*llm.Output, error) {
	if !strings.Contains(j.Instructions, llm.OutcomeTool) {
		return nil, errors.New("backend wasn't told to report the outcome")
	}
	byName := map[string]llm.Tool{}
	for _, t := range j.Tools {
		byName[t.Name] = t
	}
	for _, step := range s {
		t, ok := byName[step.tool]
		if !ok {
			return nil, errors.New("tool not offered: " + step.tool)
		}
		_, _ = t.Call(ctx, step.args) // like a model, carry on after tool errors
	}
	return &llm.Output{Text: "finished"}, nil
}

// testAgent serves a "chat" plugin: read (read-only), post (fails while
// failPosts > 0), and expired (a sign-in that fails mid-run).
func testAgent(failPosts int, dryRun bool, s script) *llm.Agent {
	return testAgentReading(failPosts, dryRun, s, "hello")
}

// testAgentReading is testAgent whose read returns readResult.
func testAgentReading(failPosts int, dryRun bool, s script, readResult string) *llm.Agent {
	var mu sync.Mutex // calls can come in parallel
	newServer := func() (*sdk.Server, error) {
		srv := sdk.NewServer(&sdk.Implementation{Name: "chat"}, nil)
		ro := &sdk.ToolAnnotations{ReadOnlyHint: true}
		sdk.AddTool(srv, &sdk.Tool{Name: "read", Annotations: ro}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
			return textResult(readResult, false), nil, nil
		})
		sdk.AddTool(srv, &sdk.Tool{Name: "post"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
			mu.Lock()
			defer mu.Unlock()
			if failPosts > 0 {
				failPosts--
				return textResult("channel is externally shared", true), nil, nil
			}
			return textResult("posted", false), nil, nil
		})
		return srv, nil
	}
	return &llm.Agent{
		Connect: func(ctx context.Context, name string) (*mcp.Session, error) {
			srv, err := newServer()
			if err != nil {
				return nil, err
			}
			return (&mcp.Client{}).Serve(ctx, name, srv)
		},
		Backend: s, DryRun: dryRun,
	}
}

func textResult(text string, isError bool) *sdk.CallToolResult {
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}, IsError: isError}
}
