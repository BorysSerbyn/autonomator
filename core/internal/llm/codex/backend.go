// Package codex is the codex backend: headless OpenAI Codex CLI (`codex
// exec`) on its own sign-in, through the protocol of its version.
package codex

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

// Name is the backend's llm.backend value.
const Name = "codex"

// backend is the codex backend: OpenAI's Codex CLI on its own sign-in.
type backend struct{ env llm.Env }

// New is the codex backend on e.
func New(e llm.Env) llm.Backend { return &backend{env: e} }

// login and mcp keep, for a minute, whether Codex is signed in and has the
// app's MCP server: the scheduler asks every pass, and each check runs codex.
var login, mcp llm.Cache

// ForgetMCP drops what's kept of Codex's MCP server (it changed).
func ForgetMCP() { mcp.Forget() }

// ForgetLogin drops what's kept of Codex's sign-in.
func ForgetLogin() { login.Forget() }

// find is the installed Codex: its binary, and the protocol for its version.
func (b *backend) find() (string, Protocol, error) {
	return llm.FindCLI(b.env, FindCodex, At)
}

func (*backend) Name() string { return Name }

func (b *backend) New() (llm.Runner, error) {
	path, protocol, err := b.find()
	if err != nil {
		return nil, err
	}
	return &llm.CLI{Tool: &Codex{Path: path, Protocol: protocol}}, nil
}

// Experimental: tried only with a fake model provider.
func (*backend) Experimental() bool                               { return true }
func (*backend) Settings() []string                               { return nil }
func (*backend) ModelProviders() []string                         { return []string{llm.OpenAIProvider} }
func (*backend) DefaultModel() string                             { return "Codex's default" }
func (*backend) AgentModel(model string) (string, error)          { return Model(model) }
func (*backend) Builtins() *llm.BuiltinSet                        { return NewestCodex().Builtins() }
func (*backend) CheckBuiltins(names []string) error               { return CheckCodexBuiltins(names) }
func (*backend) ModelProblem(string) *llm.Problem                 { return nil }
func (*backend) ReachModel(context.Context, string) *llm.Problem  { return nil }
func (*backend) Usage() string                                    { return usage.KindNone }
func (*backend) PlanUsage(context.Context) ([]usage.Limit, error) { return nil, nil }
func (*backend) Keys() []llm.Key                                  { return nil }

func (b *backend) Ready() (string, string) {
	path, protocol, err := b.find()
	if err != nil {
		return llm.CLIProblem("Codex", err, ErrNoCodex, "Codex isn't installed (no codex command found): install it from "+
			"https://developers.openai.com/codex/cli and sign in to it with `"+NewestCodex().LoginCommand()+"`"), ""
	}
	problem, _ := login.Get(path, func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		problem, err := CodexLoginStatus(ctx, path, protocol)
		if err != nil {
			return "", nil // can't tell: a run says so if it isn't
		}
		return problem, nil
	})
	if problem != "" {
		return "Codex isn't signed in (" + problem + "): run `" + protocol.LoginCommand() + "` in a terminal", ""
	}
	return "", ""
}

// MCPProblem is kept a minute (run status asks every pass); one it can't
// tell is the problem.
func (b *backend) MCPProblem(ctx context.Context) (string, bool, error) {
	path, protocol, err := b.find()
	if err != nil {
		return "", false, nil
	}
	problem, err := mcp.Get(path, func() (string, error) { return mcpConfig(path, protocol).Problem(ctx) })
	if err != nil {
		problem = "can't tell whether Codex has " + product.Command + "'s MCP server: " + err.Error()
	}
	return problem, true, nil
}

func (b *backend) ConnectMCP(ctx context.Context, command []string) (bool, bool, error) {
	path, protocol, err := b.find()
	if err != nil {
		return false, false, nil
	}
	already, err := mcpConfig(path, protocol).Connect(ctx, command)
	ForgetMCP()
	return already, true, err
}

// mcpConfig is Codex's MCP servers, in its own config.
func mcpConfig(path string, p Protocol) llm.MCPConfig {
	name := product.Command
	return llm.MCPConfig{
		Name: name, CLI: "Codex", Command: "codex", Missing: "its sessions don't list its tools",
		Server: func(ctx context.Context) (llm.MCPServer, bool, error) {
			out, err := RunCodex(ctx, path, p.MCPListArgs()...)
			if err != nil {
				return llm.MCPServer{}, false, err
			}
			return p.MCPServer(out, name)
		},
		Remove: func(ctx context.Context) error {
			_, err := RunCodex(ctx, path, p.MCPRemoveArgs(name)...)
			return err
		},
		Add: func(ctx context.Context, command []string) error {
			_, err := RunCodex(ctx, path, p.MCPAddArgs(name, command)...)
			return err
		},
	}
}
