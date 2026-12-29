package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

var contractsDir = filepath.Join("..", "..", "..", "contracts")

func contractSchema(t *testing.T, v any) *jsonschema.Resolved {
	t.Helper()
	b := ok(json.Marshal(v))(t)
	var s jsonschema.Schema
	must(t, json.Unmarshal(b, &s))
	r := ok(s.Resolve(&jsonschema.ResolveOptions{BaseURI: "file:///contracts/"}))(t)
	return r
}

func contractFile(t *testing.T, name string) any {
	t.Helper()
	b := ok(os.ReadFile(filepath.Join(contractsDir, name)))(t)
	var v any
	must(t, yaml.Unmarshal(b, &v))
	return v
}

func validates(t *testing.T, s *jsonschema.Resolved, what string, v any) {
	t.Helper()
	b := ok(json.Marshal(v))(t)
	var instance any
	must(t, json.Unmarshal(b, &instance))
	if err := s.Validate(instance); err != nil {
		t.Errorf("%s doesn't match its contract: %v\n%s", what, err, b)
	}
}

func serveContract(t *testing.T) (args, outputs map[string]*jsonschema.Resolved) {
	t.Helper()
	var doc struct {
		Commands []struct {
			Command string
			Args    any
			Output  string
		}
	}
	b, err := os.ReadFile(filepath.Join(contractsDir, "serve.yaml"))
	if err == nil {
		err = yaml.Unmarshal(b, &doc)
	}
	if err != nil {
		t.Fatal(err)
	}
	args, outputs = map[string]*jsonschema.Resolved{}, map[string]*jsonschema.Resolved{}
	for _, c := range doc.Commands {
		args[c.Command] = contractSchema(t, c.Args)
		outputs[c.Command] = contractSchema(t, contractFile(t, c.Output))
	}
	return args, outputs
}

func TestServeAnswersMatchContracts(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	src := "---\nautonomator.schedule: \"0 * * * *\"\nautonomator.each-run: stands-alone\n---\nhi"
	enginetest.WritePrompt(t, a.Layout.Automations(), "timesheet", src)
	lastHoursGap(t, a, "timesheet")
	started := time.Now().Add(-time.Minute)
	finished := started.Add(time.Second)
	enginetest.SaveRun(t, a, history.Entry{Run: runstatus.Run{Hook: "timesheet", Origin: occurrence.Manual, StartedAt: started, FinishedAt: &finished, Outcome: runstatus.OutcomeSuccess}, Result: &llm.Result{Backend: "claude-code", Outcome: llm.OutcomeDone, Text: "Filed."}})
	enginetest.Daemon(t, a.Layout.Config())
	enginetest.AddStream(t, a, "cal", "executable: ./watch\nmode: poll\n", "true\n", true)
	enginetest.AddHook(t, a, "open-meet", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: cal, type: meeting.started}\n", "cat\n", true)
	if _, err := a.SetEnabled(engine.Hooks, "timesheet", true); err != nil {
		t.Fatal(err)
	}
	id := history.RunID("timesheet", started)

	message := contractSchema(t, contractFile(t, "serve-message.schema.json"))
	request := contractSchema(t, contractFile(t, "serve-request.schema.json"))
	args, outputs := serveContract(t)
	lists := map[string]*jsonschema.Resolved{}
	for _, list := range []string{"automations list", "streams list"} {
		lists[strings.Fields(list)[0]] = contractSchema(t, contractFile(t, filepath.Join("cli", strings.ReplaceAll(list, " ", "-")+".schema.json")))
	}
	rows := func(what string, v any) {
		var m remote.Message
		raw, _ := json.Marshal(v)
		_ = json.Unmarshal(raw, &m)
		for name, list := range m.Rows {
			validates(t, lists[name], what+": "+name, list)
		}
	}
	c := startServe(t, a.Layout.Config(), true)
	validates(t, message, "hello", remote.Message{Type: "hello", Hello: c.hello})
	recordGaps(t, a, "timesheet")
	enginetest.Daemon(t, a.Layout.Config())
	for {
		var raw json.RawMessage
		must(t, c.conn.Receive(&raw))
		var m remote.Message
		_ = json.Unmarshal(raw, &m)
		validates(t, message, m.Type+" message", raw)
		rows(m.Type+" message", raw)
		if m.Type == "status" && slices.ContainsFunc(m.Status.Reaching(), func(r runstatus.Reason) bool { return r.Gaps && r.Health == runstatus.HealthAttention }) {
			break
		}
	}
	for _, q := range []struct {
		command string
		args    map[string]any
	}{
		{"automations show", map[string]any{"automation": "timesheet"}},
		{"automations show", map[string]any{"automation": "open-meet"}},
		{"streams show", map[string]any{"stream": "cal"}},
		{"runs", map[string]any{"routine": "timesheet"}}, {"runs show", map[string]any{"id": id}},
		{"status", map[string]any{"detail": "graph", "hide": []any{"shared"}, "show": []any{"internal"}}},
		{"status", map[string]any{"detail": "evaluators", "width": 760, "height": 700}},
	} {
		validates(t, request, q.command+" request", serve.Request{ID: 1, Command: q.command, Args: q.args})
		if q.args != nil {
			validates(t, args[q.command], q.command+" args", q.args)
		}
		res := c.ask(t, q.command, q.args)
		if res.ExitCode != 0 {
			t.Errorf("%s: %+v", q.command, res)
			continue
		}
		validates(t, message, q.command+" response", remote.Message{Type: "response", Response: &res})
		validates(t, outputs[q.command], q.command+" output", res.Output)
	}

	examples, _ := filepath.Glob(filepath.Join(contractsDir, "examples", "serve", "*.json"))
	if len(examples) == 0 {
		t.Fatal("no examples")
	}
	for _, path := range examples {
		name := filepath.Base(path)
		s := message
		if cmd := strings.TrimSuffix(name, ".json"); !strings.HasSuffix(cmd, ".message") {
			if s = outputs[strings.ReplaceAll(cmd, "-", " ")]; s == nil {
				t.Errorf("examples/serve/%s: serve has no such command", name)
				continue
			}
		}
		validates(t, s, "examples/serve/"+name, contractFile(t, filepath.Join("examples", "serve", name)))
		rows("examples/serve/"+name, contractFile(t, filepath.Join("examples", "serve", name)))
	}
}
