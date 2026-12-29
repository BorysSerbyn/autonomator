package api

import (
	"context"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

func TestGenkitRejectsEnvironment(t *testing.T) {
	_, err := (&Genkit{}).Run(context.Background(), llm.Job{Folder: "/tmp"})
	if err == nil || !strings.Contains(err.Error(), "agent CLI backend") {
		t.Fatalf("got %v", err)
	}
}

func TestAnthropicRejectsEffort(t *testing.T) {
	anthropicJob := llm.Job{Name: "r", Source: "---\nmodel: anthropic/claude-sonnet-5-5\n---\nGo.", MaxTurns: 3, Effort: "high"}
	if _, err := (&Genkit{Connection: Connection{URL: AnthropicURL}, APIKey: "sk-ant-test"}).Run(context.Background(), anthropicJob); err == nil || !strings.Contains(err.Error(), "effort") {
		t.Fatalf("Anthropic API models must reject effort: %v", err)
	}
}
