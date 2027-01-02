package cli

import (
	"bytes"
	"context"
	"encoding/base64"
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

	"github.com/BorysSerbyn/autonomator/core/internal/cli/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func TestSetupIsTheSetupProblems(t *testing.T) {
	enginetest.UsePlanUsage(t)
	a := enginetest.Fixture(t, map[string]string{"old": "queue"}, nil)
	cfg := a.Layout.Config()
	connectClaude(t, cfg)
	enginetest.Daemon(t, cfg)
	if got := cliJSON[views.SetupOutput](t, cfg, "setup"); len(got.Problems) != 0 {
		t.Errorf("a trusted routine on: %+v", got)
	}
	src := "---\nautonomator.llmProviders: [claude-code]\nautonomator.outcome: {done: It did it., nothingToDo: []}\nautonomator.schedule: \"20 9 * * 1-5\"\n---\nGo.\n"
	mustCLI(t, cfg, "routines", "create", "fresh", "--source", src)
	status := func() *runstatus.Status {
		return &ok(a.Status(context.Background(), engine.StatusQuery{Detail: runstatus.DetailAll}))(t).Status
	}
	freshSetup := func(r runstatus.Reason) bool { return r.Setup && strings.Contains(r.Text, "fresh") }
	if p := setupAbout(t, cfg, "fresh"); !hasAction(p, "trust", "automations", "trust", "fresh", "--yes") || !p.Review || p.Hook != "fresh" ||
		!slices.ContainsFunc(status().Reaching(), freshSetup) {
		t.Errorf("a routine added off and never trusted: %+v %v", p, status().Reaching())
	}
	cliSays(t, cfg, "Resumed fresh", "routines", "trust", "fresh", "--yes", "--resume")
	if p := setupAbout(t, cfg, "fresh"); p != nil || slices.ContainsFunc(status().Reaching(), freshSetup) {
		t.Errorf("after turning it on: %+v %v", p, status().Reaching())
	}
	mustCLI(t, cfg, "routines", "pause", "fresh")
	if p := setupAbout(t, cfg, "fresh"); p != nil {
		t.Errorf("paused on purpose: %+v", p)
	}
	mustCLI(t, cfg, "settings", "set", "automations.old.timeout", "1h")
	raw, _ := os.ReadFile(cfg)
	_ = os.WriteFile(cfg, []byte(strings.Replace(string(raw), "1h", "bogus", 1)), 0o600)
	enginetest.FilesChanged(t, a)
	if p := setupAbout(t, cfg, "old"); p != nil {
		t.Errorf("a broken routine is setup: %+v", p)
	}
}

func TestStopNothingRunning(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"idle": "queue"}, nil)
	enginetest.Daemon(t, a.Layout.Config())
	cliFails(t, a.Layout.Config(), "idle isn't running", "stop", "idle")
}

func TestAnAutomationGoingIsntDeleted(t *testing.T) {
	gate := make(chan struct{})
	defer close(gate)
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, map[string]chan struct{}{"r": gate})
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "start", "r")
	enginetest.WaitOutcome(t, a, "r", runstatus.OutcomeRunning)
	cliFails(t, cfg, "r has a run going: stop it first (`"+product.Command+" stop r --all`)", "automations", "delete", "r")
	if v := cliJSON[views.HookView](t, cfg, "automations", "show", "r"); v.Actions.Has("delete") {
		t.Fatalf("delete offered while a run is going: %+v", v.Actions)
	}
	mustCLI(t, cfg, "stop", "r")
	mustCLI(t, cfg, "automations", "delete", "r")
	enginetest.WritePrompt(t, a.Layout.Automations(), "r", "---\nautonomator.outcome: {done: It went., nothingToDo: []}\n---\nGo.\n")
	enginetest.FilesChanged(t, a)
	if run := enginetest.LastRun(a, "r"); run == nil || run.FinishedAt == nil {
		t.Fatalf("made again, it shows a run that never ends: %+v", run)
	}
}

func TestUsageLimitPlan(t *testing.T) {
	enginetest.UsePlanUsage(t, usage.Limit{Kind: "session", Percent: 95, ResetsAt: time.Now().Add(time.Hour)})
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	if out, _ := cli(t, cfg, "usage"); !strings.Contains(out, "95%") || !strings.Contains(out, "Scheduled runs don't start") {
		t.Fatalf("usage:\n%s", out)
	}
}

func (limitBackend) Name() string { return "claude-code" }

func (b limitBackend) Run(context.Context, llm.Job) (*llm.Output, error) { return nil, b.err }

func TestEachProvidersUsageIsItsOwnAndLastsARestart(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue", "paid": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.UseBackend(t, limitBackend{&llm.PlanLimitError{Window: "weekly", ResetsAt: time.Now().Add(2 * time.Hour), Message: "You've hit your weekly limit"}})
	enginetest.UseAPI(t, &enginetest.Backend{As: "anthropic", Costs: []float64{0.5}})
	for _, name := range []string{"anthropic", "another"} {
		enginetest.AddProvider(t, cfg, name, map[string]string{"url": api.AnthropicURL, "model": "claude-haiku-5-5", "budget-window-usd": "1"})
	}
	enginetest.SaveSettings(t, a, "paid", map[string]string{"llmProviders": "anthropic"})
	stop := enginetest.Daemon(t, cfg)
	_, _ = cli(t, cfg, "run", "r")
	mustCLI(t, cfg, "run", "paid")
	for _, when := range []string{"before", "after"} {
		of := func(name string) views.UsageReport { return cliJSON[[]views.UsageReport](t, cfg, "usage", name)[0] }
		if plan := of("claude-code"); !plan.Over || plan.Kind != usage.KindPlan {
			t.Errorf("%s a restart, Claude Code's: %+v", when, plan)
		}
		for name, spent := range map[string]float64{"anthropic": 0.5, "another": 0} {
			if is := of(name); is.Over || is.Kind != usage.KindBudget || is.Windows[0].SpentUSD == nil || *is.Windows[0].SpentUSD != spent {
				t.Errorf("%s a restart, %s's: %+v", when, name, is)
			}
		}
		stop()
		stop = enginetest.Daemon(t, cfg)
	}
}

func TestUsageLimitBudget(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.UseAPI(t, &enginetest.Backend{As: "anthropic", Costs: []float64{1, 0.5}})
	enginetest.AddProvider(t, cfg, "anthropic", map[string]string{"url": api.AnthropicURL, "model": "claude-haiku-5-5", "budget-window-usd": "1"})
	enginetest.SaveSettings(t, a, "r", map[string]string{"llmProviders": "anthropic"})
	enginetest.SaveRun(t, a, history.Entry{Run: runstatus.Run{Hook: "r", Origin: occurrence.Manual, StartedAt: time.Now().Add(-time.Minute), Outcome: runstatus.OutcomeSuccess},
		Result: &llm.Result{Backend: "anthropic", CostUSD: 0.25}})
	enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "run", "r")
	mustCLI(t, cfg, "run", "r")
	if out, err := cli(t, cfg, "usage"); !strings.Contains(out, "$1.75") || !strings.Contains(out, "past its $1.00 budget") {
		t.Fatalf("usage: %v\n%s", err, out)
	}
	if of := cliJSON[[]views.UsageReport](t, cfg, "usage", "claude-code")[0]; of.Provider != "claude-code" || of.Kind == usage.KindBudget {
		t.Fatalf("another provider's: %+v", of)
	}
	cliFails(t, cfg, "nowhere", "usage", "nowhere")
}

func TestPlanUsageFallback(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	connectClaude(t, cfg)
	enginetest.Daemon(t, cfg)
	if _, err := a.Usage(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	step := func() *views.SetupProblem { return setupAbout(t, cfg, "the plan's usage can't be read") }
	if p := step(); !hasAction(p, "install", "usage", "statusline", "install") {
		t.Fatalf("no plan usage problem: %+v", p)
	}
	settings := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "settings.json")
	_ = os.WriteFile(settings, []byte(`{"statusLine": {"type": "command", "command": "printf mine"}}`), 0o600)
	mustCLI(t, cfg, "usage", "statusline", "install")
	if p := step(); p != nil {
		t.Errorf("installed, yet: %+v", p)
	}
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"--config", cfg, "usage", "statusline", "--" + statusline.WrapsFlag, base64.RawURLEncoding.EncodeToString([]byte(`{"command": "printf mine"}`))})
	root.SetIn(strings.NewReader(fmt.Sprintf(`{"rate_limits":{"five_hour":{"used_percentage":33,"resets_at":%d}}}`, time.Now().Add(time.Hour).Unix())))
	if err := root.Execute(); err != nil || out.String() != "mine" {
		t.Errorf("status line printed %q (%v)", out.String(), err)
	}
	if rep, _ := a.Usage(context.Background(), ""); rep[0].Windows[0].UsedPercent == nil || *rep[0].Windows[0].UsedPercent != 33 {
		t.Errorf("not recorded: %+v", rep)
	}
	mustCLI(t, cfg, "usage", "statusline", "uninstall")
	if b, _ := os.ReadFile(settings); !strings.Contains(string(b), `"command": "printf mine"`) {
		t.Errorf("not put back:\n%s", b)
	}
}

func setupWith(t *testing.T, cfg, input string, providerOnly bool) string {
	t.Helper()
	a := enginetest.Load(t, cfg)
	cmd, _, err := NewRoot().Find([]string{"setup"})
	if err != nil {
		t.Fatal(err)
	}
	must(t, cmd.ParseFlags([]string{"--config", cfg}))
	cmd.SetContext(context.Background())
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader(input))
	if err := setupInteractive(cmd, a, providerOnly); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return out.String()
}

func TestSetupAsksForAProviderUntilThereIsOne(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	const asks = "Which provider"
	needsOne := func() any { return cliJSON[settingOut](t, cfg, "settings", "get", "llm.needs-provider").Value }
	if got := setupWith(t, cfg, "", true); !strings.Contains(got, asks) || needsOne() != true {
		t.Fatalf("no answer:\n%s", got)
	}
	if got := setupWith(t, cfg, "9\nnone\n", true); !strings.Contains(got, "9 isn't one of them") || needsOne() != false {
		t.Fatalf("choosing none:\n%s", got)
	}
	if got := setupWith(t, cfg, "", false); strings.Contains(got, asks) {
		t.Fatalf("none is needed, and it asked again:\n%s", got)
	}
	mustCLI(t, cfg, "providers", "add", "desk", "http://localhost:1/v1")
	if got := setupWith(t, cfg, "", false); strings.Contains(got, asks) {
		t.Fatalf("there's one, and it asked again:\n%s", got)
	}
	if got := setupWith(t, cfg, "", true); !strings.Contains(got, "Now: desk") || !strings.Contains(got, asks) || strings.Contains(got, "only programs") {
		t.Fatalf("asked to add another:\n%s", got)
	}
}

func TestSetupInteractiveAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":[{"id":"qwen3:8b"},{"id":"llama3.2:3b"}]}`)
	}))
	defer srv.Close()
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	if out := setupWith(t, cfg, "api\nlocalhost:1\n"+srv.URL+"/v1\nmine\n7\n2\n", false); !strings.Contains(out, "isn't an http(s) URL") || !strings.Contains(out, "The server has:\n    1. qwen3:8b\n    2. llama3.2:3b\n") || !strings.Contains(out, "All set.") {
		t.Errorf("a server's models:\n%s", out)
	}
	if m, _ := cli(t, cfg, "settings", "get", "providers.mine.model"); !strings.Contains(m, "llama3.2:3b") {
		t.Errorf("model by number: %s", m)
	}
	mustCLI(t, cfg, "plugins", "add", "ollama", "--url", srv.URL, "--auth", "headers", "--header", "Authorization=Bearer {ollama-key}")
	if out := setupWith(t, cfg, "ollama-2\n\n", true); !strings.Contains(out, "ollama-2") {
		t.Errorf("a known API beside a plugin of its name:\n%s", out)
	}
	if out := setupWith(t, cfg, "api\nhttp://127.0.0.2:11434/v1\n\n\n", true); !strings.Contains(out, "[Enter: ollama-3]") {
		t.Errorf("a server whose name a plugin has:\n%s", out)
	}
	if got, _ := cli(t, cfg, "providers", "list"); !strings.Contains(got, "ollama-3") {
		t.Errorf("it added %s", got)
	}
}

func TestRunsShowToolCalls(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	started := time.Now().Add(-time.Minute)
	res := &llm.Result{Backend: "claude-code", Outcome: llm.OutcomeNothingToDo, Case: "My report is already in today's thread",
		Calls: []llm.Call{
			{Tool: "slack_read_channel", Server: "slack", Args: map[string]any{"channel": "C1"}, Result: "latest: April 2", Truncated: true, ResultSize: 9000},
			{Tool: "slack_send_message", Server: "slack", Args: map[string]any{"text": "hi"}, Write: true, Error: "not_in_channel"},
		}}
	enginetest.SaveRun(t, a, history.Entry{Run: runstatus.Run{Hook: "scrum", Origin: occurrence.Manual, StartedAt: started, Outcome: runstatus.OutcomeSuccess}, Result: res})
	enginetest.Daemon(t, a.Layout.Config())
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
	for _, dry := range []bool{true, false} {
		stop := enginetest.Daemon(t, a.Layout.Config())
		if _, err := a.RunByDaemon(context.Background(), engine.RunAsked{Name: "r", DryRun: dry}, io.Discard); err == nil || !strings.Contains(err.Error(), "weekly limit") {
			t.Fatalf("the run (dry %t) hit the limit, yet: %v", dry, err)
		}
		rep, err := a.Usage(context.Background(), "")
		if err != nil || !rep[0].Over || !strings.Contains(rep[0].Reason, "weekly limit is reached") {
			t.Errorf("after a limit hit (dry %t): %+v %v", dry, rep, err)
		}
		stop()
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
	*b.memories = append(*b.memories, j.Input["appMemories"].(string))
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
	enginetest.Daemon(t, cfg)
	for _, args := range [][]string{
		{"memory", "add", "Weeks start on Monday", "--routine", "standup"},
		{"memory", "add", "The team's thread is in #eng-updates", "--routine", "standup"},
		{"memory", "add", "not for standup", "--routine", "other"},
	} {
		mustCLI(t, cfg, args...)
	}
	if _, err := a.RunByDaemon(context.Background(), engine.RunAsked{Name: "standup"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.Contains(got[0], "Monday") || !strings.Contains(got[0], "#eng-updates") || strings.Contains(got[0], "not for standup") {
		t.Fatalf("standup's prompt got: %q", got)
	}
	_, _ = cli(t, cfg, "settings", "set", "memories.max-chars", "200")
	cliFails(t, cfg, "compact", "memory", "add", strings.Repeat("long ", 40), "--routine", "standup")
	cliFails(t, cfg, "routine", "memory", "add", "for every one")
	_, _ = cli(t, cfg, "settings", "set", "memories.max-chars", "4000")
	_, _ = cli(t, cfg, "memory", "add", "Weeks begin on Mondays", "--routine", "standup")
	mustCLI(t, cfg, "memory", "rm", memory.Of("standup", "The team's thread is in #eng-updates").ID)
	mustCLI(t, cfg, "memory", "add", "Use the staging API", "--routine", "standup")
	cliFails(t, cfg, "your decision", "memory", "compact", "--routine", "standup")
	out, err := cli(t, cfg, "memory", "compact", "--routine", "standup", "--yes")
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
	enginetest.SaveRun(t, a, history.Entry{Run: runstatus.Run{Hook: "scrum", Origin: occurrence.Manual, StartedAt: started, Outcome: runstatus.OutcomeSuccess}})
	enginetest.Daemon(t, a.Layout.Config())
	var opened string
	orig := browser.Open
	browser.Open = func(target string) error { opened = target; return nil }
	t.Cleanup(func() { browser.Open = orig })
	got := cliJSON[history.Entry](t, a.Layout.Config(), "runs", "show", "--open", history.RunID("scrum", started))
	if got.Hook != "scrum" || opened == "" {
		t.Errorf("answered %+v, opened %q", got, opened)
	}
}
