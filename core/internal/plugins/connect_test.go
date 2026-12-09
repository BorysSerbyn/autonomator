package plugins

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

// testServer is an MCP server that only answers requests carrying wantHeader.
func testServer(t *testing.T, sse bool, wantKey, wantValue string) string {
	t.Helper()
	srv := sdk.NewServer(&sdk.Implementation{Name: "t"}, nil)
	sdk.AddTool(srv, &sdk.Tool{Name: "ping"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "pong"}}}, nil, nil
	})
	var h http.Handler
	if sse {
		h = sdk.NewSSEHandler(func(*http.Request) *sdk.Server { return srv }, nil)
	} else {
		h = sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wantKey != "" && r.Header.Get(wantKey) != wantValue {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

func connectAndPing(t *testing.T, spec pluginapi.ServerSpec, store secrets.Store) error {
	t.Helper()
	if err := config.ValidateServer("t", spec); err != nil {
		t.Fatal(err)
	}
	set := &Set{Servers: map[string]pluginapi.ServerSpec{"t": spec}, Secrets: store, Client: &mcp.Client{Name: "test", Tokens: tokens{store}}}
	s, err := set.Connect(context.Background(), "t")
	if err != nil {
		return err
	}
	defer s.Close()
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: "ping"})
	if err != nil {
		return err
	}
	if got := pluginapi.ResultText(res); got != "pong" {
		t.Fatalf("ping = %q", got)
	}
	return nil
}

func TestRemoteAPIKeyHeader(t *testing.T) {
	url := testServer(t, false, "Authorization", "Bearer sk-1")
	spec := pluginapi.ServerSpec{URL: url, Auth: pluginapi.AuthHeaders, Headers: map[string]string{"Authorization": "Bearer {t-key}"}}

	store := secrets.NewMemory()
	if err := connectAndPing(t, spec, store); !errors.Is(err, mcp.ErrNeedsReauth) {
		t.Fatalf("missing key: want needs-reauth, got %v", err)
	}
	_ = store.Set("t-key", "sk-1")
	if err := connectAndPing(t, spec, store); err != nil {
		t.Fatalf("with key: %v", err)
	}
}

func TestRemotePublicServer(t *testing.T) {
	url := testServer(t, false, "X-Workspace", "acme")
	spec := pluginapi.ServerSpec{URL: url, Auth: pluginapi.AuthNone, Headers: map[string]string{"X-Workspace": "acme"}}
	if err := connectAndPing(t, spec, secrets.NewMemory()); err != nil {
		t.Fatal(err)
	}
}

func TestRemoteSSE(t *testing.T) {
	url := testServer(t, true, "X-Key", "k1")
	spec := pluginapi.ServerSpec{URL: url, Transport: pluginapi.TransportSSE, Auth: pluginapi.AuthHeaders, Headers: map[string]string{"X-Key": "{t-key}"}}
	store := secrets.NewMemory()
	_ = store.Set("t-key", "k1")
	if err := connectAndPing(t, spec, store); err != nil {
		t.Fatal(err)
	}
}

func TestCommandEnvSecrets(t *testing.T) {
	store := secrets.NewMemory()
	set := &Set{Servers: map[string]pluginapi.ServerSpec{"x": {Command: "srv", Env: map[string]string{"TOKEN": "{tok}", "MODE": "fast"}}}, Secrets: store}
	if _, err := set.resolved("x"); !errors.Is(err, mcp.ErrNeedsReauth) {
		t.Fatalf("missing secret: %v", err)
	}
	_ = store.Set("tok", "s3cret")
	spec, err := set.resolved("x")
	if err != nil {
		t.Fatal(err)
	}
	if spec.Env["TOKEN"] != "s3cret" || spec.Env["MODE"] != "fast" {
		t.Fatalf("env = %v", spec.Env)
	}
}

func TestConnectStdioMissingSecretNeedsReauth(t *testing.T) {
	set := &Set{Servers: map[string]pluginapi.ServerSpec{"paired": {Command: "/bin/true", Env: map[string]string{"CRED": "{paired-client-credential}"}}},
		Secrets: secrets.NewMemory(), Client: &mcp.Client{}}
	if _, err := set.Connect(context.Background(), "paired"); !errors.Is(err, mcp.ErrNeedsReauth) {
		t.Fatalf("err = %v, want ErrNeedsReauth", err)
	}
}
