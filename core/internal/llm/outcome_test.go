package llm

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type script []struct {
	tool string
	args map[string]any
}

func (script) Name() string { return "script" }

func (s script) Run(ctx context.Context, j Job) (*Output, error) {
	if !strings.Contains(j.Instructions, OutcomeTool) {
		return nil, errors.New("backend wasn't told to report the outcome")
	}
	byName := map[string]Tool{}
	for _, t := range j.Tools {
		byName[t.Name] = t
	}
	for _, step := range s {
		t, ok := byName[step.tool]
		if !ok {
			return nil, errors.New("tool not offered: " + step.tool)
		}
		_, _ = t.Call(ctx, step.args)
	}
	return &Output{Text: "finished"}, nil
}

func call(tool string, args map[string]any) struct {
	tool string
	args map[string]any
} {
	return struct {
		tool string
		args map[string]any
	}{tool, args}
}

func report(outcome string) struct {
	tool string
	args map[string]any
} {
	return call(OutcomeTool, map[string]any{"outcome": outcome, "reason": "because", "evidence": "what showed it"})
}

func reportCase(kase string) struct {
	tool string
	args map[string]any
} {
	return call(OutcomeTool, map[string]any{"outcome": OutcomeNothingToDo, "reason": "because", "case": kase, "evidence": "what showed it"})
}

var scrum = Contract{
	Done:        "A reply is posted in today's stand-up thread.",
	NothingToDo: []string{"Already replied in today's thread", "No stand-up today (a holiday)"},
	Writes:      []string{"post"},
}

func testAgent(failPosts int, dryRun bool, s script) *Agent {
	return testAgentReading(failPosts, dryRun, s, "hello")
}

func testAgentReading(failPosts int, dryRun bool, s script, readResult string) *Agent {
	var mu sync.Mutex
	newServer := func() (*sdk.Server, error) {
		srv := sdk.NewServer(&sdk.Implementation{Name: "chat"}, nil)
		ro := &sdk.ToolAnnotations{ReadOnlyHint: true}
		sdk.AddTool(srv, &sdk.Tool{Name: "read", Annotations: ro}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
			return textResult(readResult, false), nil, nil
		})
		sdk.AddTool(srv, &sdk.Tool{Name: "post"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
			mu.Lock()
			defer mu.Unlock()
			if failPosts > 0 {
				failPosts--
				return textResult("channel is externally shared", true), nil, nil
			}
			return textResult("posted", false), nil, nil
		})
		return srv, nil
	}
	return &Agent{
		Connect: serving(map[string]func() (*sdk.Server, error){"chat": newServer}),
		Backend: s, DryRun: dryRun,
	}
}

func run(t *testing.T, ag *Agent) (*Result, error) {
	t.Helper()
	return runWith(t, ag, Contract{})
}

func runWith(t *testing.T, ag *Agent, c Contract) (*Result, error) {
	t.Helper()
	return ag.Run(context.Background(), Request{Name: "r", Servers: []string{"chat"}, Tools: []string{"read", "post"}, Contract: c})
}

func TestOutcomes(t *testing.T) {
	for name, tc := range map[string]struct {
		failPosts int
		dryRun    bool
		contract  Contract
		steps     script
		wantErr   string
		outcome   string
	}{
		"done":                         {steps: script{call("post", nil), report(OutcomeDone)}, outcome: OutcomeDone},
		"no report":                    {steps: script{call("post", nil)}, wantErr: "without reporting"},
		"reported failed":              {steps: script{report(OutcomeFailed)}, wantErr: "reported it failed"},
		"write refused, model says ok": {failPosts: 1, steps: script{call("post", nil), report(OutcomeDone)}, wantErr: "post failed: channel is externally shared"},
		"dry run intercepts writes":    {failPosts: 5, dryRun: true, steps: script{call("post", nil), report(OutcomeDone)}, outcome: OutcomeDone},
		"bad report then good":         {steps: script{call(OutcomeTool, map[string]any{"outcome": "great"}), report(OutcomeDone)}, outcome: OutcomeDone},

		"nothing to do, none declared":   {steps: script{call("read", nil), report(OutcomeNothingToDo)}, wantErr: "without reporting"},
		"nothing to do, a declared case": {contract: scrum, steps: script{call("read", nil), reportCase(scrum.NothingToDo[1])}, outcome: OutcomeNothingToDo},
		"nothing to do, an undeclared case": {contract: scrum, steps: script{call("read", nil),
			reportCase("No stand-up message in the channel")}, wantErr: "without reporting"},
		"done without the declared write": {contract: scrum, steps: script{call("read", nil), report(OutcomeDone)}, wantErr: "without reporting"},
		"done after the declared write":   {contract: scrum, steps: script{call("post", nil), report(OutcomeDone)}, outcome: OutcomeDone},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := runWith(t, testAgent(tc.failPosts, tc.dryRun, tc.steps), tc.contract)
			if tc.wantErr == "" {
				if err != nil || res.Outcome != tc.outcome {
					t.Fatalf("got outcome %q, err %v; want %q", res.Outcome, err, tc.outcome)
				}
				return
			}
			var failed *RoutineFailedError
			if !errors.As(err, &failed) || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want a routine failure containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestInstructionsFromTheContract(t *testing.T) {
	in := scrum.Instructions()
	for _, want := range append([]string{scrum.Done, "needs a successful post", "When unsure, failed"}, scrum.NothingToDo...) {
		if !strings.Contains(in, want) {
			t.Errorf("instructions don't say %q:\n%s", want, in)
		}
	}
	if in := (Contract{}).Instructions(); strings.Contains(in, "nothing_to_do") || !strings.Contains(in, OutcomeTool) {
		t.Errorf("without a contract:\n%s", in)
	}
}

type parallel []string

func (parallel) Name() string { return "parallel" }

func (p parallel) Run(ctx context.Context, j Job) (*Output, error) {
	byName := map[string]Tool{}
	for _, t := range j.Tools {
		byName[t.Name] = t
	}
	var wg sync.WaitGroup
	for _, name := range p {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = byName[name].Call(ctx, nil)
		}()
	}
	wg.Wait()
	_, err := byName[OutcomeTool].Call(ctx, map[string]any{"outcome": OutcomeDone, "reason": "ok"})
	return &Output{Text: "finished"}, err
}

func TestConcurrentCallsAreRecorded(t *testing.T) {
	calls := parallel{}
	for range 10 {
		calls = append(calls, "read", "post")
	}
	ag := testAgent(1000, false, nil)
	ag.Backend = calls
	res, _ := run(t, ag)
	if res.ToolCalls != len(calls)+1 || len(res.Calls) != len(calls)+1 {
		t.Fatalf("%d tool calls, %d recorded; want %d", res.ToolCalls, len(res.Calls), len(calls)+1)
	}
	for _, c := range res.Calls[:len(calls)] {
		if failed := c.Error != ""; failed != (c.Tool == "post") {
			t.Errorf("call %s has error %q", c.Tool, c.Error)
		}
	}
}

func TestASignInFailureOutranksWhatTheModelReported(t *testing.T) {
	reauth := &mcp.NeedsReauthError{Server: "chat"}
	err := verdict(&Result{reauth: reauth, Writes: []Write{{Tool: "post", Error: "refused"}}, reported: &reported{outcome: OutcomeDone}}, Contract{})
	if !errors.Is(err, mcp.ErrNeedsReauth) {
		t.Fatalf("sign-in failure: %v", err)
	}
}

func TestAStructuredResultIsDone(t *testing.T) {
	schema := map[string]any{"type": "object", "properties": map[string]any{"fruit": map[string]any{"type": "string"}}, "required": []any{"fruit"}}
	ag := testAgent(0, false, nil)
	ag.Backend = backendFunc(func(context.Context, Job) (*Output, error) {
		return &Output{Schema: schema, Structured: map[string]any{"fruit": "fig"}}, nil
	})
	if res, err := run(t, ag); err != nil || res.Outcome != OutcomeDone {
		t.Fatalf("structured result: %v %+v", err, res)
	}
}
