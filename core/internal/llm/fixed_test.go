package llm

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type modelTrying struct {
	calls []map[string]any
	shown Tool
	said  []*sdk.CallToolResult
}

func (*modelTrying) Name() string { return "trying" }

func (m *modelTrying) Run(ctx context.Context, j Job) (*Output, error) {
	for _, t := range j.Tools {
		if t.Name != "note" {
			continue
		}
		m.shown = t
		for _, args := range m.calls {
			out, err := t.Call(ctx, args)
			if err != nil {
				return nil, err
			}
			m.said = append(m.said, out)
		}
	}
	return &Output{Text: "finished"}, nil
}

func notesAndMore(got *[]string) Connect {
	return serving(map[string]func() (*sdk.Server, error){"notes": func() (*sdk.Server, error) {
		srv := sdk.NewServer(&sdk.Implementation{Name: "notes"}, nil)
		reads := func(_ context.Context, r *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			*got = append(*got, string(r.Params.Arguments))
			return textResult("noted", false), nil
		}
		srv.AddTool(&sdk.Tool{Name: "note", Description: "Takes a note", InputSchema: json.RawMessage(`{"type": "object", "required": ["project", "text"],
			"properties": {"project": {"$ref": "#/$defs/project"}, "text": {"type": "string"}}, "$defs": {"project": {"type": "string", "enum": ["acme", "other"]}}}`)}, reads)
		srv.AddTool(&sdk.Tool{Name: "projects", InputSchema: json.RawMessage(`{"type": "object"}`)}, reads)
		return srv, nil
	}})
}

func TestTheModelCantChangeAFixedValue(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		var got []string
		model := &modelTrying{calls: []map[string]any{
			{"text": "a"},
			{"text": "b", "project": "acme"},
			{"text": "c", "project": "other"},
			{"text": "d", "Project": "other"},
		}}
		ag := &Agent{Connect: notesAndMore(&got), Backend: model, DryRun: dryRun}
		res, _ := ag.Run(t.Context(), Request{Name: "x", Servers: []string{"notes"}, Tools: []string{"note"}, Fixed: Fixed{"notes": {"project": "acme"}}})
		if shown := asJSON(model.shown.InputSchema["properties"]) + asJSON(model.shown.InputSchema["required"]); strings.Contains(shown, "project") {
			t.Errorf("dry run %v: the model is offered it: %s", dryRun, shown)
		}
		if refused := []bool{model.said[0].IsError, model.said[1].IsError, model.said[2].IsError, model.said[3].IsError}; !slices.Equal(refused, []bool{false, false, true, true}) {
			t.Errorf("dry run %v: refused %v", dryRun, refused)
		}
		want := []string{`{"project":"acme","text":"a"}`, `{"project":"acme","text":"b"}`}
		if dryRun {
			want = nil
		}
		if !slices.Equal(got, want) {
			t.Errorf("dry run %v: the plugin was sent %q", dryRun, got)
		}
		if res == nil || res.Calls[0].Args["project"] != "acme" || !strings.Contains(res.Calls[2].Error, "fixed") {
			t.Errorf("dry run %v: recorded %+v", dryRun, res)
		}
	}
}

func TestAPluginThatCantBeHeldToAValueIsRefused(t *testing.T) {
	for why, tt := range map[string]struct {
		tools []string
		fixed map[string]any
	}{
		"projects takes no project":    {[]string{"note", "projects"}, map[string]any{"project": "acme"}},
		`doesn't take "mine"`:          {[]string{"note"}, map[string]any{"project": "mine"}},
		"lists none of its tools":      {nil, map[string]any{"project": "acme"}},
		"note takes no proj, so it ca": {[]string{"note"}, map[string]any{"proj": "acme"}},
	} {
		var got []string
		model := &modelTrying{calls: []map[string]any{{"text": "a"}}}
		_, err := (&Agent{Connect: notesAndMore(&got), Backend: model}).Run(t.Context(), Request{Name: "x", Servers: []string{"notes"}, Tools: tt.tools, Fixed: Fixed{"notes": tt.fixed}})
		if wrong := (*ToolsError)(nil); !errors.As(err, &wrong) || !strings.Contains(err.Error(), why) || len(got) > 0 {
			t.Errorf("%s: got %v, and the plugin was sent %q", why, err, got)
		}
	}
}
