package llm

import (
	"context"
	"net/http"
	"os/exec"
	"runtime"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type callingCLI struct{ fakeCLI }

func (*callingCLI) Command(ctx context.Context, r CLIRun) (*exec.Cmd, error) {
	go func() {
		authed := &http.Client{Transport: bearer{r.MCP.Token}}
		s, err := sdk.NewClient(&sdk.Implementation{Name: "fake"}, nil).Connect(context.Background(),
			&sdk.StreamableClientTransport{Endpoint: r.MCP.URL, HTTPClient: authed}, nil)
		if err != nil {
			return
		}
		_, _ = s.CallTool(context.Background(), &sdk.CallToolParams{Name: "wait", Arguments: map[string]any{}})
	}()
	return exec.CommandContext(ctx, "/bin/sh", "-c", "sleep 60"), nil
}

func waitingAgent(wait func(ctx context.Context)) *Agent {
	connect := serving(map[string]func() (*sdk.Server, error){"plugin": func() (*sdk.Server, error) {
		s := sdk.NewServer(&sdk.Implementation{Name: "plugin"}, nil)
		sdk.AddTool(s, &sdk.Tool{Name: "wait"}, func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, struct{}, error) {
			wait(ctx)
			return nil, struct{}{}, ctx.Err()
		})
		return s, nil
	}})
	return &Agent{Connect: connect, Backend: &CLI{Tool: &callingCLI{}}}
}

func runFor(ctx context.Context, t *testing.T, a *Agent) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = a.Run(ctx, Request{Name: "t", Source: "Wait.", Servers: []string{"plugin"}, Tools: []string{"wait"}})
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the run didn't end")
	}
}

func TestARunsEndEndsItsToolCalls(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("its stand-in agent CLI is a shell script")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cancelled := make(chan struct{})
	a := waitingAgent(func(ctx context.Context) {
		cancel()
		<-ctx.Done()
		close(cancelled)
	})
	runFor(ctx, t, a)
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Error("the tool call wasn't cancelled")
	}
}

func TestARunEndsDespiteAPluginIgnoringItsEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("its stand-in agent CLI is a shell script")
	}
	orig := closeGrace
	closeGrace = 50 * time.Millisecond
	t.Cleanup(func() { closeGrace = orig })
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runFor(ctx, t, waitingAgent(func(context.Context) { cancel(); <-release }))
}
