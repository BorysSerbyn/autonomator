package wire

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/BorysSerbyn/autonomator/relay/internal/contracttest"
)

func TestTypesMatchTheContracts(t *testing.T) {
	for schema, v := range map[string]any{
		"serve-message.schema.json":     Message{},
		"serve-request.schema.json":     Request{},
		"cli/status.schema.json":        Status{},
		"cli/routines-list.schema.json": []Routine{},
		"cli/hooks-list.schema.json":    []Hook{},
		"cli/runs.schema.json":          Runs{},
		"cli/runs-show.schema.json":     RunDetail{},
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
	var hello, status Message
	var routines []Routine
	var hooks []Hook
	var runs Runs
	var run RunDetail
	example(t, "hello.message.json", &hello)
	example(t, "status.message.json", &status)
	example(t, "routines-list.json", &routines)
	example(t, "hooks-list.json", &hooks)
	example(t, "runs.json", &runs)
	example(t, "runs-show.json", &run)
	if hello.Hello == nil || !hello.Hello.ReadOnly || hello.Hello.Protocol != Protocol || status.Status == nil ||
		status.Status.Health != "attention" || status.Status.Routines[0].Gaps != 1 || !status.Status.Reasons[0].Gaps ||
		routines[0].ScheduleText != "Every hour" || hooks[0].On.Stream != "cal" || runs.Runs[0].Outcome != "success" ||
		run.Result == nil || run.Result.Text == "" {
		t.Fatalf("%+v %+v %+v %+v %+v %+v", hello, status, routines, hooks, runs, run)
	}
}

func TestAHookFromACoreBeforeStreamsNamesItsStream(t *testing.T) {
	var h Hook
	if err := json.Unmarshal([]byte(`{"name": "open", "enabled": true, "on": {"watcher": "cal", "type": "meeting.started"}}`), &h); err != nil {
		t.Fatal(err)
	}
	if h.On.Stream != "cal" || h.On.Type != "meeting.started" {
		t.Fatalf("%+v", h.On)
	}
}

func TestAFailedResponseSaysWhy(t *testing.T) {
	for _, c := range []struct {
		r    Response
		want string
	}{
		{Response{ExitCode: 1, Error: "Error: no such run\x1b[0m\n"}, "no such run[0m"},
		{Response{ExitCode: 2}, "it failed (exit 2)"},
	} {
		if err := c.r.Err(); err == nil || err.Error() != c.want {
			t.Errorf("%+v: %v", c.r, err)
		}
	}
	if (Response{}).Err() != nil {
		t.Error("success failed")
	}
}
