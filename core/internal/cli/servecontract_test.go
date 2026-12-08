package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/agent"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var contractsDir = filepath.Join("..", "..", "..", "contracts")

// contractSchema is a schema from contracts/, read as JSON or YAML.
func contractSchema(t *testing.T, v any) *jsonschema.Resolved {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	r, err := s.Resolve(&jsonschema.ResolveOptions{BaseURI: "file:///contracts/"})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func contractFile(t *testing.T, name string) any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(contractsDir, name))
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := yaml.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func validates(t *testing.T, s *jsonschema.Resolved, what string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var instance any
	if err := json.Unmarshal(b, &instance); err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(instance); err != nil {
		t.Errorf("%s doesn't match its contract: %v\n%s", what, err, b)
	}
}

// serveContract is contracts/serve.yaml's args and output schema by command.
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

// What serve --read-only answers, and the examples in contracts/examples/serve,
// match the contracts a client builds on.
func TestServeAnswersMatchContracts(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	src := "---\nautonomator.schedule: \"0 * * * *\"\nautonomator.each-run: stands-alone\n---\nhi"
	if err := os.WriteFile(filepath.Join(a.Layout.Routines(), "timesheet.prompt"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	lastHoursGap(t, a, "timesheet")
	enginetest.AddWatcher(t, a, "cal", "executable: ./watch\nmode: poll\n", "true\n", true)
	enginetest.AddHook(t, a, "open-meet", hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {watcher: cal, type: meeting.started}\n", "cat\n", true)
	started := time.Now().Add(-time.Minute)
	finished := started.Add(time.Second)
	if err := history.Save(a.Layout.History(), history.Entry{Routine: "timesheet", Trigger: occurrence.Manual, StartedAt: started, FinishedAt: &finished,
		Outcome: runstatus.OutcomeSuccess, Result: &agent.Result{Backend: "claude-code", Outcome: agent.OutcomeDone, Text: "Filed.", Writes: []agent.Write{}}}); err != nil {
		t.Fatal(err)
	}
	id := history.RunID("timesheet", started)
	if err := runstatus.Record(a.Layout.RunStatus(), "timesheet", runstatus.Run{ID: id, StartedAt: started, FinishedAt: &finished, Outcome: runstatus.OutcomeSuccess}, time.Now()); err != nil {
		t.Fatal(err)
	}

	message := contractSchema(t, contractFile(t, "serve-message.schema.json"))
	request := contractSchema(t, contractFile(t, "serve-request.schema.json"))
	args, outputs := serveContract(t)
	c := startServe(t, a.Layout.Config(), true)
	validates(t, message, "hello", remote.Message{Type: "hello", Hello: c.hello})
	recordGaps(t, a, "timesheet")
	for {
		var raw json.RawMessage
		if err := c.conn.Receive(&raw); err != nil {
			t.Fatal(err)
		}
		var m remote.Message
		_ = json.Unmarshal(raw, &m)
		validates(t, message, m.Type+" message", raw)
		if m.Type == "status" {
			if m.Status.Health != runstatus.HealthAttention {
				t.Errorf("no gaps to catch up in %s", raw)
			}
			break
		}
	}
	for _, q := range []struct {
		command string
		args    map[string]any
	}{
		{"status", nil}, {"routines list", nil}, {"routines show", map[string]any{"routine": "timesheet"}},
		{"hooks list", nil}, {"hooks show", map[string]any{"hook": "open-meet"}},
		{"watchers list", nil}, {"watchers show", map[string]any{"watcher": "cal"}},
		{"runs", map[string]any{"routine": "timesheet"}}, {"runs show", map[string]any{"id": id}},
	} {
		validates(t, request, q.command+" request", remote.Request{ID: 1, Command: q.command, Args: q.args})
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
	}
}
