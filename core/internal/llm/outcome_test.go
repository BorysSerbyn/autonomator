package llm

import (
	"context"
	"errors"
	"slices"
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
		"no report":                    {steps: script{call("post", nil)}, wantErr: "ended without reporting an outcome"},
		"reported failed":              {steps: script{report(OutcomeFailed)}, wantErr: "reported it failed"},
		"write refused, model says ok": {failPosts: 1, steps: script{call("post", nil), report(OutcomeDone)}, wantErr: "post failed: channel is externally shared"},
		"dry run intercepts writes":    {failPosts: 5, dryRun: true, steps: script{call("post", nil), report(OutcomeDone)}, outcome: OutcomeDone},
		"bad report then good":         {steps: script{call(OutcomeTool, map[string]any{"outcome": "great"}), report(OutcomeDone)}, outcome: OutcomeDone},

		"nothing to do, none declared":   {steps: script{call("read", nil), report(OutcomeNothingToDo)}, wantErr: "ended without reporting an outcome"},
		"nothing to do, a declared case": {contract: scrum, steps: script{call("read", nil), reportCase(scrum.NothingToDo[1])}, outcome: OutcomeNothingToDo},
		"nothing to do, an undeclared case": {contract: scrum, steps: script{call("read", nil),
			reportCase("No stand-up message in the channel")}, wantErr: "ended without reporting an outcome"},
		"done without the declared write": {contract: scrum, steps: script{call("read", nil), report(OutcomeDone)}, wantErr: "ended without reporting an outcome"},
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
			var failed *RunFailedError
			if !errors.As(err, &failed) || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want a routine failure containing %q", err, tc.wantErr)
			}
		})
	}
}

type small struct {
	calls  []string
	output Output
}

func (small) Name() string     { return "small" }
func (small) ContextSize() int { return 4096 }

func (s small) Run(ctx context.Context, j Job) (*Output, error) {
	if j.Instructions != "" {
		return nil, errors.New("asked a small model for more than its prompt")
	}
	for _, t := range j.Tools {
		if t.Name == OutcomeTool {
			return nil, errors.New("offered a small model the outcome tool")
		}
		if slices.Contains(s.calls, t.Name) {
			_, _ = t.Call(ctx, nil)
		}
	}
	return &s.output, nil
}

func TestASmallModelIsntAskedForAnOutcome(t *testing.T) {
	writes := Contract{Done: "Posted.", Writes: []string{"post"}}
	for name, tc := range map[string]struct {
		model     small
		failPosts int
		contract  Contract
		wantErr   string
	}{
		"an answer":                     {model: small{output: Output{Text: "All quiet."}}},
		"a write and no answer":         {model: small{calls: []string{"post"}}, contract: writes},
		"without its declared write":    {model: small{output: Output{Text: "Posted!"}}, contract: writes, wantErr: "post never succeeded"},
		"a refused write":               {model: small{calls: []string{"post"}, output: Output{Text: "Posted!"}}, failPosts: 1, wantErr: "post failed: channel is externally shared"},
		"cut off":                       {model: small{output: Output{Text: "All qu", Unfinished: "its model ran out of room"}}, wantErr: "ran out of room"},
		"cut off after a refused write": {model: small{calls: []string{"post"}, output: Output{Text: "All qu", Unfinished: "its model ran out of room"}}, failPosts: 1, wantErr: "post failed: channel is externally shared"},
		"nothing at all":                {wantErr: "ended with no answer"},
	} {
		t.Run(name, func(t *testing.T) {
			ag := testAgent(tc.failPosts, false, nil)
			ag.Backend = tc.model
			res, err := runWith(t, ag, tc.contract)
			if tc.wantErr == "" {
				if err != nil || res.Outcome != OutcomeDone || !res.NotAsked {
					t.Fatalf("got %q (%s), err %v", res.Outcome, res.Reason, err)
				}
				return
			}
			var failed *RunFailedError
			if !errors.As(err, &failed) || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestASignInFailureOutranksWhatTheModelReported(t *testing.T) {
	reauth := &mcp.NeedsReauthError{Server: "chat"}
	err := verdict(&Result{reauth: reauth, reported: &reported{outcome: OutcomeDone}}, Contract{}, "")
	if !errors.Is(err, mcp.ErrNeedsReauth) {
		t.Fatalf("sign-in failure: %v", err)
	}
}
