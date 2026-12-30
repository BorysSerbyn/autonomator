package llm

import (
	"strings"
	"testing"
	"time"
)

func TestAFamilyIsTheNewestModelOfItAProviderHas(t *testing.T) {
	on := func(day int) time.Time { return time.Date(2026, 10, day, 0, 0, 0, 0, time.UTC) }
	saysFamilies := Served{Listed: true, Models: []ServedModel{
		{"claude-haiku-5", "haiku", on(1)}, {"claude-haiku-5-5", "haiku", on(9)}, {"claude-opus-5-6", "opus", on(8)}, {"claude-experiment-1", "", on(20)},
	}}
	namesOnly := Served{Listed: true, Models: []ServedModel{
		{"gpt-6-sol", "", on(1)}, {"gpt-6.2-sol", "", on(9)}, {"gpt-6.2-sol-2026-10-09", "", on(9)}, {"gpt-6-luna", "", on(3)},
		{"gpt-5-mini", "", on(4)}, {"gpt-realtime-2.1-mini", "", on(5)}, {"text-embedding-9", "", on(6)},
	}}
	noDates := Served{Listed: true, Models: []ServedModel{
		{ID: "qwen3:latest"}, {ID: "deepseek-coder:6.7b"}, {ID: "anthropic/claude-haiku-5.5"}, {ID: "openai/gpt-6-sol"}, {ID: "openai/gpt-6.2-sol"},
	}}
	lacks := map[string]AskedByName{}
	for _, name := range []string{"experiment", "gpt-7-sol", "mini", "deepseek-coder", "sol"} {
		lacks[name] = AskedByName{Lacks: true}
	}
	saysFamilies.Named, namesOnly.Named, noDates.Named = lacks, lacks, lacks
	for _, tc := range []struct {
		on           Served
		named, exact string
		wrong        string
	}{
		{on: saysFamilies, named: "haiku", exact: "claude-haiku-5-5"},
		{on: saysFamilies, named: "claude-haiku-5", exact: "claude-haiku-5"},
		{on: saysFamilies, named: "experiment", wrong: "doesn't have the model experiment"},
		{on: namesOnly, named: "sol", exact: "gpt-6.2-sol"},
		{on: namesOnly, named: "gpt-luna", exact: "gpt-6-luna"},
		{on: namesOnly, named: "gpt-6-sol", exact: "gpt-6-sol"},
		{on: namesOnly, named: "gpt-7-sol", wrong: "doesn't have the model gpt-7-sol"},
		{on: namesOnly, named: "mini", wrong: "more than one kind of model called mini: gpt-mini, gpt-realtime-mini"},
		{on: noDates, named: "qwen3", exact: "qwen3"},
		{on: noDates, named: "sol-9", exact: "sol-9"},
		{on: noDates, named: "deepseek-coder", wrong: "doesn't have"},
		{on: noDates, named: "haiku", exact: "anthropic/claude-haiku-5.5"},
		{on: noDates, named: "sol", wrong: "doesn't say which of its sol models is the newest"},
		{on: Served{}, named: "haiku", exact: "haiku"},
	} {
		id, err := tc.on.Exactly(tc.named)
		if id != tc.exact || (err == nil) != (tc.wrong == "") || err != nil && !strings.Contains(err.Error(), tc.wrong) {
			t.Errorf("%s: %q %v, want %q %q", tc.named, id, err, tc.exact, tc.wrong)
		}
	}
}
