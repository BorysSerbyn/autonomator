package wire

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func contract(t *testing.T, name string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", name))
	if err != nil {
		t.Fatal(err)
	}
	var node map[string]any
	if err := json.Unmarshal(b, &node); err != nil {
		t.Fatal(err)
	}
	return node
}

// The relay's types read a core's JSON by the names contracts/ gives it:
// each field is a property of its schema.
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
		checkFields(t, schema, reflect.TypeOf(v), contract(t, schema))
	}
}

func checkFields(t *testing.T, where string, typ reflect.Type, node map[string]any) {
	t.Helper()
	for typ.Kind() == reflect.Slice || typ.Kind() == reflect.Pointer {
		if typ.Kind() == reflect.Slice {
			node, _ = node["items"].(map[string]any)
		}
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct || typ == reflect.TypeOf(time.Time{}) {
		return
	}
	props, _ := node["properties"].(map[string]any)
	for i := range typ.NumField() {
		f := typ.Field(i)
		if f.Anonymous {
			checkFields(t, where, f.Type, node)
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if props[name] == true {
			continue
		}
		prop, ok := props[name].(map[string]any)
		if !ok {
			t.Errorf("%s: no property %q (%s.%s)", where, name, typ.Name(), f.Name)
			continue
		}
		checkFields(t, where+"."+name, f.Type, prop)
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

// The contracts' examples of what serve sends read as the relay's types.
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
		routines[0].ScheduleText != "Every hour" || hooks[0].On.Watcher != "cal" || runs.Runs[0].Outcome != "success" ||
		run.Result == nil || run.Result.Text == "" {
		t.Fatalf("%+v %+v %+v %+v %+v %+v", hello, status, routines, hooks, runs, run)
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
