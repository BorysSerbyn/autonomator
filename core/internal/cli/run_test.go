package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/cli/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func TestSetupSteps(t *testing.T) {
	connectClaude(t)
	a := enginetest.Fixture(t, map[string]string{"old": "queue"}, nil)
	cfg := a.Layout.Config()
	steps := func() (views.SetupOutput, map[string]views.SetupStep) {
		t.Helper()
		got := cliJSON[views.SetupOutput](t, cfg, "setup")
		m := map[string]views.SetupStep{}
		for _, s := range got.Steps {
			m[s.Step+" "+s.Subject] = s
		}
		return got, m
	}
	if got, m := steps(); !got.Done || !m["turn-on old"].Done {
		t.Errorf("a trusted routine on: %+v", got)
	}
	src := "---\nautonomator.outcome: {done: It did it., nothingToDo: []}\nautonomator.schedule: \"20 9 * * 1-5\"\n---\nGo.\n"
	mustCLI(t, cfg, "routines", "create", "fresh", "--source", src)
	status := func() *runstatus.Status { s, _ := runstatus.Load(a.Layout.RunStatus()); return s }
	got, m := steps()
	if s := m["turn-on fresh"]; s.Done || s.Optional || !slices.Contains(s.Commands, "autono automations trust fresh --yes --resume") ||
		!strings.Contains(s.Ask, "and run it on its schedule (At 09:20, Monday through Friday)") || got.Done || got.Remaining != 1 {
		t.Errorf("turn-on step: %+v (%d remaining)", s, got.Remaining)
	}
	mustCLI(t, cfg, "routines", "trust", "fresh", "--yes")
	cliSays(t, cfg, "Resumed fresh", "routines", "trust", "fresh", "--yes", "--resume")
	freshSetup := func(r runstatus.Reason) bool { return r.Setup && strings.Contains(r.Text, "fresh") }
	if _, m = steps(); !m["turn-on fresh"].Done || slices.ContainsFunc(status().Reasons, freshSetup) {
		t.Errorf("after turning it on: %+v %v", m["turn-on fresh"], status().Reasons)
	}
	mustCLI(t, cfg, "routines", "pause", "fresh")
	info, _ := os.Stat(a.Layout.RunStatus())
	if got, m = steps(); !m["turn-on fresh"].Optional || !got.Done {
		t.Errorf("paused again: %+v", m["turn-on fresh"])
	}
	if after, _ := os.Stat(a.Layout.RunStatus()); !after.ModTime().Equal(info.ModTime()) {
		t.Error("setup --json rewrote run status")
	}
	mustCLI(t, cfg, "settings", "set", "routines.old.timeout", "1h")
	raw, _ := os.ReadFile(cfg)
	_ = os.WriteFile(cfg, []byte(strings.Replace(string(raw), "1h", "bogus", 1)), 0o600)
	if _, m = steps(); !strings.Contains(m["routine old"].Status, "timeout") {
		t.Errorf("broken settings: %+v", m["routine old"])
	}
}

func TestStopNothingRunning(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"idle": "queue"}, nil)
	cliFails(t, a.Layout.Config(), "idle isn't running", "stop", "idle")
}

func TestUsageLimitPlan(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	r, _ := a.Runnable("r")
	scheduled := engine.RunOptions{Occurrence: occurrence.At("r", occurrence.OnEvent, time.Now())}
	enginetest.UsePlanUsage(usage.Limit{Kind: "session", Percent: 95, ResetsAt: time.Now().Add(time.Hour)})
	if out, _ := cli(t, cfg, "usage"); !strings.Contains(out, "95%") || !strings.Contains(out, "Scheduled runs don't start") {
		t.Fatalf("usage:\n%s", out)
	}
	if _, err := a.Run(context.Background(), r, scheduled); err == nil || !strings.Contains(err.Error(), "skipped: the Claude plan's 5-hour usage is at 95%") {
		t.Fatalf("scheduled run past the limit: %v", err)
	}
	if _, err := a.Run(context.Background(), r, engine.RunOptions{}); err != nil {
		t.Fatalf("a run started by hand was stopped: %v", err)
	}
	if out, _ := cli(t, cfg, "doctor"); !strings.Contains(out, "scheduled runs don't start") {
		t.Errorf("doctor doesn't say:\n%s", out)
	}
}

func TestUsageLimitHoldsBackEvents(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	enginetest.UsePlanUsage(usage.Limit{Kind: "session", Percent: 95, ResetsAt: time.Now().Add(time.Hour)})
	r, _ := a.Runnable("r")
	ev := occurrence.Observed{ID: "e1", Type: "meeting", Stream: "cal", At: time.Now()}
	_, err := a.Run(context.Background(), r, engine.RunOptions{Occurrence: occurrence.Of("r", occurrence.OnEvent, ev)})
	if err == nil || !strings.Contains(err.Error(), "skipped: the Claude plan's 5-hour usage is at 95%") {
		t.Fatalf("an event's run past the limit: %v", err)
	}
	if _, err := a.Run(context.Background(), r, engine.RunOptions{Occurrence: occurrence.At("r", occurrence.CatchUp, time.Now())}); err != nil {
		t.Fatalf("a catch-up was held back: %v", err)
	}
}

func (limitBackend) Name() string { return "limit" }

func (b limitBackend) Run(context.Context, llm.Job) (*llm.Output, error) { return nil, b.err }

func TestUsageLimitBudget(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.Set(t, cfg, "llm.backend", "api")
	enginetest.Set(t, cfg, "llm.budget.window-usd", "1")
	at := time.Now().Add(-time.Hour)
	for i, run := range []struct {
		backend string
		cost    float64
	}{{"api", 1}, {"api", 0.5}, {"claude-code", 1.5}} {
		started := at.Add(time.Duration(i) * time.Minute)
		_ = history.Save(a.Layout.History(), history.Entry{Run: runstatus.Run{ID: history.RunID("r", started), Hook: "r", Origin: occurrence.Manual, StartedAt: started, Outcome: runstatus.OutcomeSuccess}, Result: &llm.Result{Backend: run.backend, CostUSD: run.cost}})
	}
	if out, _ := cli(t, cfg, "usage"); !strings.Contains(out, "$1.50") || !strings.Contains(out, "past its $1.00 budget") {
		t.Fatalf("usage:\n%s", out)
	}
	r, _ := a.Runnable("r")
	loaded := enginetest.Load(t, cfg)
	_, err := loaded.Run(context.Background(), r, engine.RunOptions{Occurrence: occurrence.At("r", occurrence.OnEvent, time.Now())})
	if err == nil || !strings.Contains(err.Error(), "skipped: LLM spend in the last 5h is $1.50") {
		t.Fatalf("scheduled run over the budget: %v", err)
	}
	if run := enginetest.LastRun(a, "r"); run == nil || run.Outcome != runstatus.OutcomeSkipped {
		t.Fatalf("recorded as %+v", run)
	}
}

func TestPlanUsageFallback(t *testing.T) {
	connectClaude(t)
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	if _, err := a.Usage(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	step := func() views.SetupStep { return setupStep(t, cfg, engine.StepUsage, "") }
	if s := step(); s.Step == "" || s.Done {
		t.Fatalf("no unfinished plan usage step: %+v", s)
	}
	settings := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "settings.json")
	_ = os.WriteFile(settings, []byte(`{"statusLine": {"type": "command", "command": "printf mine"}}`), 0o600)
	mustCLI(t, cfg, "usage", "statusline", "install")
	if s := step(); !s.Done {
		t.Errorf("installed, yet: %+v", s)
	}
	root := NewRoot(nil)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"--config", cfg, "usage", "statusline"})
	root.SetIn(strings.NewReader(fmt.Sprintf(`{"rate_limits":{"five_hour":{"used_percentage":33,"resets_at":%d}}}`, time.Now().Add(time.Hour).Unix())))
	if err := root.Execute(); err != nil || out.String() != "mine" {
		t.Errorf("status line printed %q (%v)", out.String(), err)
	}
	if rep, _ := a.Usage(context.Background(), time.Now()); rep.Windows[0].UsedPercent == nil || *rep.Windows[0].UsedPercent != 33 {
		t.Errorf("not recorded: %+v", rep)
	}
	mustCLI(t, cfg, "usage", "statusline", "uninstall")
	if b, _ := os.ReadFile(settings); !strings.Contains(string(b), `"command": "printf mine"`) {
		t.Errorf("not put back:\n%s", b)
	}
}

func TestSignInPrepares(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	p := pluginapi.Plugin{Name: "pt-app", Prepare: "1. Create the app.", InProcess: &pluginapi.InProcess{
		Serve:   func(pluginapi.Host) (*sdk.Server, error) { return nil, nil },
		Secrets: []pluginapi.SecretSpec{{Name: "token", Prompt: "the token"}},
	}}
	a := enginetest.Load(t, cfg, p)
	t.Cleanup(func() { _ = logout(a, "pt-app") })
	var out bytes.Buffer
	ui := &terminalUI{prompt: &prompt{in: bufio.NewReader(strings.NewReader("n\n")), out: &out}}
	if err := a.SignIns().Login(context.Background(), "pt-app", ui); err == nil || strings.Contains(out.String(), "Paste the token") {
		t.Fatalf("went on without the preparation done: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "1. Create the app.") {
		t.Errorf("preparation not shown:\n%s", out.String())
	}
	out.Reset()
	ui = &terminalUI{prompt: &prompt{in: bufio.NewReader(strings.NewReader("y\nsecret\n")), out: &out}}
	must(t, a.SignIns().Login(context.Background(), "pt-app", ui))
	out.Reset()
	ui = &terminalUI{prompt: &prompt{in: bufio.NewReader(strings.NewReader("other\n")), out: &out}}
	_ = a.SignIns().Login(context.Background(), "pt-app", ui)
	if strings.Contains(out.String(), "Create the app") {
		t.Errorf("preparation shown once signed in:\n%s", out.String())
	}
}

func setupWith(t *testing.T, cfg, input string, backendOnly bool) string {
	t.Helper()
	a := enginetest.Load(t, cfg)
	cmd, _, err := NewRoot(nil).Find([]string{"setup"})
	if err != nil {
		t.Fatal(err)
	}
	must(t, cmd.ParseFlags([]string{"--config", cfg}))
	cmd.SetContext(context.Background())
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader(input))
	if err := setupInteractive(cmd, a, backendOnly); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return out.String()
}

func TestSetupBackendStep(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	backend := func() string {
		out, _ := cli(t, cfg, "settings", "get", "llm.backend", "--json")
		return out
	}
	if got := setupWith(t, cfg, "", true); !strings.Contains(got, "[Enter: choose later]") || !strings.Contains(backend(), `"isDefault": true`) {
		t.Fatalf("no answer chose a backend:\n%s\n%s", got, backend())
	}
	if got := setupWith(t, cfg, "9\n4\n", true); !strings.Contains(got, "9 isn't one of them") || !strings.Contains(backend(), `"value": "none"`) {
		t.Fatalf("choosing none:\n%s\n%s", got, backend())
	}
	if got := setupWith(t, cfg, "", true); strings.Contains(got, "Which backend") {
		t.Fatalf("a backend chosen and ready was asked again:\n%s", got)
	}
}

func TestSetupInteractiveAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":[{"id":"qwen3:8b"},{"id":"llama3.2:3b"}]}`)
	}))
	defer srv.Close()
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	if out := setupWith(t, cfg, "2\n"+srv.URL+"/v1\n7\n2\n", false); !strings.Contains(out, "The server has:\n    1. qwen3:8b\n    2. llama3.2:3b\n") || !strings.Contains(out, "All set.") {
		t.Errorf("a server's models:\n%s", out)
	}
	if m, _ := cli(t, cfg, "settings", "get", api.ModelSetting); !strings.Contains(m, "llama3.2:3b") {
		t.Errorf("model by number: %s", m)
	}
}

func TestRunsShowToolCalls(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	started := time.Now().Add(-time.Minute)
	res := &llm.Result{Backend: "claude-code", Outcome: llm.OutcomeNothingToDo, Case: "My report is already in today's thread", Writes: []llm.Write{},
		Calls: []llm.Call{
			{Tool: "slack_read_channel", Server: "slack", Args: map[string]any{"channel": "C1"}, Result: "latest: April 2", Truncated: true, ResultSize: 9000},
			{Tool: "slack_send_message", Server: "slack", Args: map[string]any{"text": "hi"}, Write: true, Error: "not_in_channel"},
		}}
	_ = history.Save(a.Layout.History(), history.Entry{Run: runstatus.Run{Hook: "scrum", Origin: occurrence.Manual, StartedAt: started, Outcome: runstatus.OutcomeSuccess}, Result: res})
	out := ok(cli(t, a.Layout.Config(), "runs", "show", history.RunID("scrum", started)))(t)
	for _, want := range []string{"tool calls (2):", "[clipped: 15 of 9000 bytes kept]", `2. slack_send_message [write] {"text":"hi"}`, "✗ not_in_channel"} {
		if !strings.Contains(out, want) {
			t.Errorf("runs show lacks %q:\n%s", want, out)
		}
	}
	var e history.Entry
	if err := json.Unmarshal([]byte(ok(cli(t, a.Layout.Config(), "runs", "show", history.RunID("scrum", started), "--json"))(t)), &e); err != nil {
		t.Fatal(err)
	}
	if c := e.Result.Calls; c[0].Clipped != "Clipped: 15 bytes of 9 KiB kept." || c[1].Clipped != "" {
		t.Errorf("the clipped notes: %+v", c)
	}
}

func TestPlanLimitHit(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	resets := time.Now().Add(2 * time.Hour).Truncate(time.Minute)
	enginetest.UseBackend(t, limitBackend{&llm.PlanLimitError{Window: "weekly", ResetsAt: resets, Message: "You've hit your weekly limit"}})
	r, _ := a.Runnable("r")
	if _, err := a.Run(context.Background(), r, engine.RunOptions{}); err == nil {
		t.Fatal("the run hit the limit, yet succeeded")
	}
	rep, err := a.Usage(context.Background(), time.Now())
	if err != nil || !rep.Over || !strings.Contains(rep.Reason, "weekly limit is reached") {
		t.Errorf("after a limit hit: %+v %v", rep, err)
	}
}

type limitBackend struct{ err error }

type partialsBackend struct{ memories *[]string }

func (partialsBackend) Name() string { return "fake" }
func (b partialsBackend) Run(ctx context.Context, j llm.Job) (*llm.Output, error) {
	if j.Name == "memory-compact" {
		return &llm.Output{
			Schema:     map[string]any{"type": "object"},
			Structured: map[string]any{"memories": []any{"Weeks start on Monday", "Use the staging API"}},
		}, nil
	}
	*b.memories = append(*b.memories, j.Partials["memories"])
	for _, tool := range j.Tools {
		if tool.Name == "report_outcome" {
			_, _ = tool.Call(ctx, map[string]any{"outcome": "done"})
		}
	}
	return &llm.Output{Text: "ok"}, nil
}

func TestMemories(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue", "other": "queue"}, nil)
	var got []string
	enginetest.UseBackend(t, partialsBackend{&got})
	cfg := a.Layout.Config()
	for _, args := range [][]string{
		{"memory", "add", "Weeks start on Monday"},
		{"memory", "add", "The team's thread is in #eng-updates", "--routine", "standup"},
		{"memory", "add", "not for standup", "--routine", "other"},
	} {
		mustCLI(t, cfg, args...)
	}
	r, _ := a.Runnable("standup")
	if _, err := a.Run(context.Background(), r, engine.RunOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.Contains(got[0], "Monday") || !strings.Contains(got[0], "#eng-updates") || strings.Contains(got[0], "not for standup") {
		t.Fatalf("standup's prompt got: %q", got)
	}
	_, _ = cli(t, cfg, "settings", "set", "memories.max-chars", "200")
	cliFails(t, cfg, "compact", "memory", "add", strings.Repeat("long ", 40))
	_, _ = cli(t, cfg, "settings", "set", "memories.max-chars", "4000")
	_, _ = cli(t, cfg, "memory", "add", "Weeks begin on Mondays")
	_, _ = cli(t, cfg, "memory", "add", "Use the staging API")
	cliFails(t, cfg, "", "memory", "compact")
	out, err := cli(t, cfg, "memory", "compact", "--yes")
	if err != nil || !strings.Contains(out, "- Weeks begin on Mondays") || !strings.Contains(out, "Saved: 2 memories, from 3") {
		t.Fatalf("compact: %s %v", out, err)
	}
	_, _ = cli(t, cfg, "routines", "delete", "other")
	if out, _ := cli(t, cfg, "memory", "list"); strings.Contains(out, "not for standup") {
		t.Fatalf("deleted routine's memories kept:\n%s", out)
	}
}

func TestRunsShowOpensTheReportAndAnswersWithTheRun(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	started := time.Now().Add(-time.Minute)
	_ = history.Save(a.Layout.History(), history.Entry{Run: runstatus.Run{Hook: "scrum", Origin: occurrence.Manual, StartedAt: started, Outcome: runstatus.OutcomeSuccess}})
	var opened string
	orig := browser.Open
	browser.Open = func(target string) error { opened = target; return nil }
	t.Cleanup(func() { browser.Open = orig })
	got := cliJSON[history.Entry](t, a.Layout.Config(), "runs", "show", "--open", history.RunID("scrum", started))
	if got.Hook != "scrum" || opened == "" {
		t.Errorf("answered %+v, opened %q", got, opened)
	}
}
