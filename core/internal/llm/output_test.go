package llm

import (
	"context"
	"testing"

	"github.com/firebase/genkit/go/genkit"
)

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
	if err := CheckOutput(s, map[string]any{"fruit": "fig", "letters": 3}, ""); err != nil {
		t.Fatalf("a matching result failed the rendered schema: %v", err)
	}
}
