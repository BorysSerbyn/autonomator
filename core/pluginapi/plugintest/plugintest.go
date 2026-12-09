package plugintest

import (
	"context"
	"fmt"
	"os"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type Host struct {
	Servers  map[string]*sdk.Server
	App      func(ctx context.Context) (*sdk.ClientSession, error)
	Name     string
	YAML     string
	Secrets  map[string]string
	Data     string
	Routine  any
	Folder   string
	Notified []pluginapi.Notice
}

var _ pluginapi.Host = (*Host)(nil)

func (h *Host) Connect(ctx context.Context, name string) (*sdk.ClientSession, error) {
	srv, ok := h.Servers[name]
	if !ok {
		return nil, fmt.Errorf("unknown plugin %q", name)
	}
	return Connect(ctx, srv)
}

func (h *Host) ConnectApp(ctx context.Context) (*sdk.ClientSession, error) {
	if h.App == nil {
		return nil, fmt.Errorf("no app MCP server in this test")
	}
	return h.App(ctx)
}

func (h *Host) AppName() string {
	if h.Name == "" {
		return "Test App"
	}
	return h.Name
}

func (h *Host) Config(v any) error { return yamlfile.DecodeStrict([]byte(h.YAML), v) }

func (h *Host) Secret(name string) (string, error) {
	v, ok := h.Secrets[name]
	if !ok {
		return "", fmt.Errorf("secret %q not set", name)
	}
	return v, nil
}

func (h *Host) DataDir() (string, error) {
	if h.Data == "" {
		return "", fmt.Errorf("no data dir in this test")
	}
	return h.Data, os.MkdirAll(h.Data, 0o700)
}

func (h *Host) RoutineConfig(v any) error {
	if h.Routine == nil {
		return nil
	}
	return yamlfile.DecodeStrict(h.Routine, v)
}

func (h *Host) Run() pluginapi.Run { return pluginapi.Run{Folder: h.Folder} }

func (h *Host) Notify(n pluginapi.Notice) (string, error) {
	h.Notified = append(h.Notified, n)
	return fmt.Sprint(len(h.Notified)), nil
}

func InMemory(s *sdk.Server) func(context.Context) (*sdk.ClientSession, error) {
	return func(ctx context.Context) (*sdk.ClientSession, error) { return Connect(ctx, s) }
}

func Connect(ctx context.Context, s *sdk.Server) (*sdk.ClientSession, error) {
	ct, st := sdk.NewInMemoryTransports()
	if _, err := s.Connect(ctx, st, nil); err != nil {
		return nil, err
	}
	return sdk.NewClient(&sdk.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
}

func Serve(t testing.TB, p pluginapi.Plugin, h pluginapi.Host) *sdk.ClientSession {
	t.Helper()
	if p.InProcess == nil {
		t.Fatalf("%s isn't an in-process plugin", p.Name)
	}
	srv, err := p.InProcess.Serve(h)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := Connect(context.Background(), srv)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if tl.Annotations == nil {
			t.Errorf("%s: tool %s must declare annotations (readOnlyHint)", p.Name, tl.Name)
		}
	}
	return cs
}
