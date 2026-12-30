package llm

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
)

func twoAccounts(dryRun bool, s script) *Agent {
	server := func(account string, extra ...string) func() (*sdk.Server, error) {
		return func() (*sdk.Server, error) {
			srv := sdk.NewServer(&sdk.Implementation{Name: account}, nil)
			for _, name := range append([]string{"search", "post"}, extra...) {
				var ann *sdk.ToolAnnotations
				if name == "search" {
					ann = &sdk.ToolAnnotations{ReadOnlyHint: true}
				}
				sdk.AddTool(srv, &sdk.Tool{Name: name, Description: "Does " + name, Annotations: ann}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
					return textResult(account, false), nil, nil
				})
			}
			return srv, nil
		}
	}
	return &Agent{
		Connect: serving(map[string]func() (*sdk.Server, error){"chat": server("chat", "react"), "chat-work": server("chat-work")}),
		Backend: s, DryRun: dryRun,
	}
}

func serving(servers map[string]func() (*sdk.Server, error)) Connect {
	return func(ctx context.Context, name string) (*mcp.Session, error) {
		srv, err := servers[name]()
		if err != nil {
			return nil, err
		}
		ct, st := sdk.NewInMemoryTransports()
		if _, err := srv.Connect(ctx, st, nil); err != nil {
			return nil, err
		}
		return sdk.NewClient(&sdk.Implementation{Name: name}, nil).Connect(ctx, ct, nil)
	}
}

var bothAccounts = []string{"chat", "chat-work"}

func offeredBy(t *testing.T, ag *Agent) map[string][]*sdk.Tool {
	t.Helper()
	offered := map[string][]*sdk.Tool{}
	for _, s := range bothAccounts {
		session, err := ag.Connect(context.Background(), s)
		if err != nil {
			t.Fatal(err)
		}
		list, err := session.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		offered[s] = list.Tools
		_ = session.Close()
	}
	return offered
}

func TestAToolTwoServersOfferMustNameItsServer(t *testing.T) {
	ag := twoAccounts(false, nil)
	_, err := MatchTools(bothAccounts, offeredBy(t, ag), []string{"search", "react"}, nil, nil)
	var wrong *ToolsError
	if !errors.As(err, &wrong) || !strings.Contains(err.Error(), "chat/search or chat-work/search") {
		t.Fatalf("an ambiguous tool: %v", err)
	}
	got, err := MatchTools(bothAccounts, offeredBy(t, ag), []string{"chat/search", "chat-work/search", "react"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		name, server, modelName string
		reads                   bool
	}{
		{"chat-work/search", "chat-work", "chat-work__search", true},
		{"chat/search", "chat", "chat__search", true},
		{"react", "chat", "", false},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if g := got[i]; g.Name != want[i].name || g.Server != want[i].server || g.ModelName != want[i].modelName || g.Reads() != want[i].reads {
			t.Errorf("tool %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	if _, err := MatchTools(bothAccounts, offeredBy(t, ag), []string{"chat-work/react"}, nil, nil); err == nil || !strings.Contains(err.Error(), "chat-work/react") {
		t.Fatalf("a tool its server doesn't offer: %v", err)
	}
}

func TestToolNames(t *testing.T) {
	for _, ok := range [][]string{{"search"}, {"chat/search", "chat-work/search"}, {"chat/search", "react"}} {
		if err := CheckToolNames(bothAccounts, ok); err != nil {
			t.Errorf("%v: %v", ok, err)
		}
	}
	for _, bad := range [][]string{{"other/search"}, {"chat/"}, {"/search"}, {"chat/a/b"}, {"chat/search", "chat__search"}} {
		if err := CheckToolNames(bothAccounts, bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestEachAccountsToolReachesItsServer(t *testing.T) {
	var seen []string
	tools := []string{"chat/search", "chat-work/search", "chat/post", "chat-work/post"}
	for _, dryRun := range []bool{false, true} {
		got := map[string]string{}
		ag := twoAccounts(dryRun, nil)
		ag.Backend = backendFunc(func(ctx context.Context, j Job) (*Output, error) {
			for _, tl := range j.Tools {
				if tl.Name == OutcomeTool {
					continue
				}
				seen = append(seen, tl.Name+": "+tl.Description)
				out, err := tl.Call(ctx, nil)
				if err != nil {
					return nil, err
				}
				got[tl.Name] = textOf(out)
			}
			return &Output{}, nil
		})
		res, _ := ag.Run(context.Background(), Request{Name: "r", Servers: bothAccounts, Tools: tools})
		if got["chat-work__search"] != "chat-work" || got["chat__search"] != "chat" {
			t.Fatalf("reads went to %v", got)
		}
		if !dryRun && (got["chat-work__post"] != "chat-work" || got["chat__post"] != "chat") {
			t.Fatalf("writes went to %v", got)
		}
		if writes := slices.DeleteFunc(slices.Clone(res.Calls), func(c Call) bool { return !c.Write }); len(writes) != 2 {
			t.Fatalf("writes: %+v", writes)
		}
		for _, c := range res.Calls {
			if !strings.HasPrefix(c.Tool, c.Server+"/") {
				t.Errorf("call recorded as %s on %s", c.Tool, c.Server)
			}
		}
	}
	if !strings.Contains(strings.Join(seen, "\n"), "chat-work__search: [chat-work] Does search") {
		t.Errorf("descriptions don't say the server:\n%s", strings.Join(seen, "\n"))
	}
}

type backendFunc func(ctx context.Context, j Job) (*Output, error)

func (backendFunc) Name() string { return "func" }

func (f backendFunc) Run(ctx context.Context, j Job) (*Output, error) { return f(ctx, j) }

func textOf(r *sdk.CallToolResult) string {
	if len(r.Content) == 0 {
		return ""
	}
	if t, ok := r.Content[0].(*sdk.TextContent); ok {
		return t.Text
	}
	return ""
}
