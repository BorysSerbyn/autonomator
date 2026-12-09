package llm_test

import (
	"context"
	"os"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
)

// TestClaudeCodeLive runs a real headless Claude Code session (uses the
// subscription). Opt in with AUTONO_LIVE_CLAUDE=1.
func TestClaudeCodeLive(t *testing.T) {
	if os.Getenv("AUTONO_LIVE_CLAUDE") == "" {
		t.Skip("set AUTONO_LIVE_CLAUDE=1")
	}
	path, err := claudecode.FindClaude()
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	tool := llm.Tool{
		Name: "secret_word", Description: "Returns the secret word.",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		Call: func(_ context.Context, _ map[string]any) (*sdk.CallToolResult, error) {
			calls = append(calls, "secret_word")
			return llm.TextResult("pineapple", false), nil
		},
	}
	src := "---\nmodel: anthropic/claude-haiku-5-5\n---\nToday is {{today}}. {{> memories}} Call secret_word and reply with only the word it returns."
	res := &llm.Result{}
	out, err := (&llm.CLI{Tool: &claudecode.ClaudeCode{Path: path}}).Run(context.Background(), llm.Job{
		Name: "live", Source: src, Input: map[string]any{"today": "Wednesday"},
		Partials: map[string]string{"memories": "Be brief."}, Tools: []llm.Tool{tool, llm.OutcomeToolFor(res, llm.Contract{})}, MaxTurns: 5,
		Instructions: llm.Contract{}.Instructions(), Effort: "low",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || !strings.Contains(strings.ToLower(out.Text), "pineapple") {
		t.Fatalf("calls=%v text=%q", calls, out.Text)
	}
	if err := llm.Verdict(res, llm.Contract{}); err != nil || res.Outcome != llm.OutcomeDone {
		t.Fatalf("the model didn't report done: %v (reported %+v)", err, llm.Reported(res))
	}
	t.Logf("text=%q in=%d out=%d cost=$%.4f", out.Text, out.InputTokens, out.OutputTokens, out.CostUSD)
}
