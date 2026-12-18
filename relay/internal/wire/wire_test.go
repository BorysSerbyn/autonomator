package wire

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/serve"

	"github.com/BorysSerbyn/autonomator/relay/internal/contracttest"
)

func TestTypesMatchTheContracts(t *testing.T) {
	for schema, v := range map[string]any{
		"serve-message.schema.json":        Message{},
		"serve-request.schema.json":        serve.Request{},
		"cli/status.schema.json":           RunStatus{},
		"cli/automations-list.schema.json": []HookView{},
		"cli/runs.schema.json":             RunsPage{},
		"cli/runs-show.schema.json":        RunRecord{},
	} {
		node := contracttest.Load(t, filepath.Join("..", "..", "..", "contracts", schema))
		contracttest.Fields(t, schema, reflect.TypeOf(v), node, node)
	}
}

func example(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "examples", "serve", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func TestTheExamplesRead(t *testing.T) {
	var hello, status, rows Message
	var list []HookView
	var runs RunsPage
	var run RunRecord
	example(t, "hello.message.json", &hello)
	example(t, "status.message.json", &status)
	example(t, "rows.message.json", &rows)
	if err := json.Unmarshal(rows.Rows["automations"], &list); err != nil {
		t.Fatal(err)
	}
	example(t, "runs.json", &runs)
	example(t, "runs-show.json", &run)
	if hello.Hello == nil || !hello.Hello.ReadOnlyKey || hello.Hello.Protocol != serve.Protocol || status.Status == nil ||
		status.Status.Health != "attention" || status.Status.Entries[0].Gaps != 1 || !status.Status.Reasons[0].Gaps ||
		len(list) < 2 || list[0].When != "Every hour" || list[0].SectionTitle == "" || list[len(list)-1].On == nil ||
		list[len(list)-1].On.Stream != "cal" || list[0].SectionTitle == list[len(list)-1].SectionTitle || runs.Runs[0].Outcome != "success" ||
		run.Result == nil || run.Result.Text == "" {
		t.Fatalf("%+v %+v %+v %+v %+v", hello, status, list, runs, run)
	}
}
