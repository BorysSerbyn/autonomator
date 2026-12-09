package llm

import (
	"context"
	"strings"
	"testing"

	"github.com/firebase/genkit/go/genkit"
)

var fruitSchema = map[string]any{
	"type":       "object",
	"properties": map[string]any{"fruit": map[string]any{"type": "string"}, "letters": map[string]any{"type": "integer"}},
	"required":   []any{"fruit", "letters"},
}

func TestCheckOutput(t *testing.T) {
	if err := CheckOutput(fruitSchema, map[string]any{"fruit": "fig", "letters": 3}); err != nil {
		t.Fatalf("valid: %v", err)
	}
	if err := CheckOutput(fruitSchema, map[string]any{"fruit": "fig"}); err == nil || !strings.Contains(err.Error(), "output schema") {
		t.Fatalf("missing field: %v", err)
	}
	if err := CheckOutput(fruitSchema, nil); err == nil {
		t.Fatal("no result accepted")
	}
}

// A routine's output: schema (picoschema) renders to the JSON schema backends get.
func TestOutputSchemaFromPrompt(t *testing.T) {
	g := genkit.Init(context.Background())
	p, err := genkit.LoadPromptFromSource(g, "---\noutput:\n  schema:\n    fruit: string\n    letters: integer\n---\nName a fruit.", "f", "")
	if err != nil {
		t.Fatal(err)
	}
	opts, err := p.Render(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s := OutputSchema(opts)
	if s == nil || s["type"] != "object" {
		t.Fatalf("schema: %#v", s)
	}
	if err := CheckOutput(s, map[string]any{"fruit": "fig", "letters": 3}); err != nil {
		t.Fatalf("a matching result failed the rendered schema: %v", err)
	}
}
