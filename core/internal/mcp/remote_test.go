package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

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

// A sign-in marked rejected that the server accepts again counts as signed
// in once more.
func TestAcceptedConnectionClearsRejected(t *testing.T) {
	url := testServer(t, false, "Authorization", "Bearer a1")
	store := newTokens()
	a := expiredAuth("http://unused", "r1")
	a.Token.Expiry = time.Now().Add(time.Hour)
	a.Rejected = true
	_ = saveAuth(store, "t", a)
	c := &Client{Name: "test", Tokens: store}
	s, err := c.Connect(context.Background(), "t", pluginapi.ServerSpec{URL: url, Auth: pluginapi.AuthOAuth})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if in, err := c.SignedIn("t"); !in || err != nil {
		t.Fatalf("signed in %v, %v; want true", in, err)
	}
}
