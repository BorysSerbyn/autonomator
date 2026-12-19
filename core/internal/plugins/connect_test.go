package plugins

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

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
	set := &Set{Listed: listed([]Plugin{{Plugin: pluginapi.Plugin{Name: "t", External: &spec}}}), Secrets: store, Client: &mcp.Client{Name: "test", Tokens: tokens{store}}}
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
	set := &Set{Listed: listed([]Plugin{{Plugin: pluginapi.Plugin{Name: "x", External: &pluginapi.ServerSpec{Command: "srv", Env: map[string]string{"TOKEN": "{tok}", "MODE": "fast"}}}}}), Secrets: store}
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
	set := &Set{Listed: listed([]Plugin{{Plugin: pluginapi.Plugin{Name: "paired", External: &pluginapi.ServerSpec{Command: "/bin/true", Env: map[string]string{"CRED": "{paired-client-credential}"}}}}}),
		Secrets: secrets.NewMemory(), Client: &mcp.Client{}}
	if _, err := set.Connect(context.Background(), "paired"); !errors.Is(err, mcp.ErrNeedsReauth) {
		t.Fatalf("err = %v, want ErrNeedsReauth", err)
	}
}

func TestConfigServersAndAccountsJoinTheBuiltinPlugins(t *testing.T) {
	builtin := []pluginapi.Plugin{
		{Name: "remote", Description: "Remote things", Dependencies: []pluginapi.Dependency{pluginapi.Permission("camera"), pluginapi.App("viewer")}, External: &pluginapi.ServerSpec{URL: "https://example.com/mcp"}},
		{Name: "notes", InProcess: &pluginapi.InProcess{Secrets: []pluginapi.SecretSpec{{Name: "key"}}}},
	}
	cfg := config.Config{
		MCPServers: map[string]config.Server{
			"remote": {ServerSpec: pluginapi.ServerSpec{URL: "https://dev.example.com/mcp"}, Permissions: []string{"camera", "accessibility"}},
			"extra":  {ServerSpec: pluginapi.ServerSpec{Command: "/bin/extra"}, Permissions: []string{"accessibility"}},
		},
		Accounts: map[string]string{"remote-work": "remote", "notes-work": "notes"},
	}
	list, err := ListOf(cfg, builtin)
	if err != nil {
		t.Fatal(err)
	}
	set := &Set{Listed: listed(list)}
	find := func(name string) Plugin {
		p, ok := set.Find(name)
		if !ok {
			t.Fatalf("no %s in %+v", name, list)
		}
		return p
	}
	if p := find("remote"); p.External.URL != "https://dev.example.com/mcp" || p.Description != "Remote things" ||
		!reflect.DeepEqual(p.Dependencies, []pluginapi.Dependency{pluginapi.Permission("camera"), pluginapi.App("viewer"), pluginapi.Permission("accessibility")}) {
		t.Fatalf("a config entry replaces the preset's server and adds its permissions to the preset's dependencies: %+v", p)
	}
	if p := find("extra"); p.External.Command != "/bin/extra" || p.Dependencies[0].Permission != "accessibility" {
		t.Fatalf("an added server: %+v", p)
	}
	if p := find("remote-work"); p.External.URL != "https://dev.example.com/mcp" || p.AccountOf != "remote" {
		t.Fatalf("an account of a server: %+v", p)
	}
	if p := find("notes-work"); p.InProcess == nil || !SignsIn(p.Plugin) {
		t.Fatalf("an account of an in-process plugin: %+v", p)
	}
	cfg.MCPServers["notes"] = config.Server{ServerSpec: pluginapi.ServerSpec{Command: "/bin/notes"}}
	if _, err := ListOf(cfg, builtin); err == nil || !strings.Contains(err.Error(), "clashes with the in-process notes plugin") {
		t.Fatalf("a config server named as an in-process plugin: %v", err)
	}
}

func listed(list []Plugin) func() []Plugin { return func() []Plugin { return list } }
