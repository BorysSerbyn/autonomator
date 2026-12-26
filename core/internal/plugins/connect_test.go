package plugins

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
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

func connectAndPing(t *testing.T, spec mcp.ServerSpec, store secrets.Store) error {
	t.Helper()
	if err := ValidateServer("t", spec); err != nil {
		t.Fatal(err)
	}
	set := &Set{Listed: listed([]Plugin{{Name: "t", Spec: spec}}), Secrets: store, Client: &mcp.Client{Name: "test", Tokens: tokens{store}}}
	s, err := set.Connect(context.Background(), "t")
	if err != nil {
		return err
	}
	defer s.Close()
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: "ping"})
	if err != nil {
		return err
	}
	if got := mcp.ResultText(res); got != "pong" {
		t.Fatalf("ping = %q", got)
	}
	return nil
}

func TestRemoteAPIKeyHeader(t *testing.T) {
	url := testServer(t, false, "Authorization", "Bearer sk-1")
	spec := mcp.ServerSpec{URL: url, Auth: mcp.AuthHeaders, Headers: map[string]string{"Authorization": "Bearer {t-key}"}}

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
	spec := mcp.ServerSpec{URL: url, Transport: mcp.TransportSSE, Auth: mcp.AuthHeaders, Headers: map[string]string{"X-Key": "{t-key}"}}
	store := secrets.NewMemory()
	_ = store.Set("t-key", "k1")
	if err := connectAndPing(t, spec, store); err != nil {
		t.Fatal(err)
	}
}

func TestCommandEnvSecrets(t *testing.T) {
	store := secrets.NewMemory()
	set := &Set{Listed: listed([]Plugin{{Name: "x", Spec: mcp.ServerSpec{Command: "srv", Env: map[string]string{"TOKEN": "{tok}", "MODE": "fast"}}}}), Secrets: store}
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
	set := &Set{Listed: listed([]Plugin{{Name: "paired", Spec: mcp.ServerSpec{Command: "/bin/true", Env: map[string]string{"CRED": "{paired-client-credential}"}}}}),
		Secrets: secrets.NewMemory(), Client: &mcp.Client{}}
	if _, err := set.Connect(context.Background(), "paired"); !errors.Is(err, mcp.ErrNeedsReauth) {
		t.Fatalf("err = %v, want ErrNeedsReauth", err)
	}
}

func TestAnAccountIsItsPluginUnderItsOwnNameAndSecrets(t *testing.T) {
	dir := t.TempDir()
	for name, source := range map[string]string{
		"remote":      "url: https://example.com/mcp\nauth: headers\nheaders: {Authorization: 'Bearer {key}'}\npermissions: [camera]\n",
		"remote-work": "accountOf: remote\n", "another": "accountOf: remote-work\n", "nobodys": "accountOf: gone\n", "round": "accountOf: about\n", "about": "accountOf: round\n",
	} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name, File), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) Plugin {
		d, err := ReadIn(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		return d.Plugin()
	}
	if p := read("remote-work"); !p.Stopped.IsZero() || p.AccountOf != "remote" || p.Spec.URL != "https://example.com/mcp" || p.Spec.Headers["Authorization"] != "Bearer {account/remote-work/key}" ||
		!reflect.DeepEqual(p.Permissions, []string{"camera"}) {
		t.Fatalf("an account of a server: %+v", p)
	}
	for name, why := range map[string]string{"another": "make it an account of remote", "nobodys": "gone, which isn't a plugin here", "round": "make it an account of round"} {
		if p := read(name); !strings.Contains(p.Stopped.String(), why) {
			t.Errorf("%s: %q, want %q", name, p.Stopped, why)
		}
	}
}

func listed(list []Plugin) func() []Plugin { return func() []Plugin { return list } }
