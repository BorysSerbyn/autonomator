// Package codex is the codex backend: headless OpenAI Codex CLI (`codex
// exec`) on its own sign-in, through the protocol of its version.
package codex

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

// Name is the backend's llm.backend value.
const Name = "codex"

// backend is the codex backend: OpenAI's Codex CLI on its own sign-in.
type backend struct {
	llm.Unsupported
	env llm.Env
}

// New is the codex backend on e.
func New(e llm.Env) llm.Backend { return &backend{env: e} }

// login and mcp keep, for a minute, whether Codex is signed in and has the
// app's MCP server: the scheduler asks every pass, and each check runs codex.
var login, mcp llm.Cache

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

// Info: experimental, tried only with a fake model provider.
func (*backend) Info() llm.Info {
	return llm.Info{Experimental: true, ModelProviders: []string{llm.OpenAIProvider}, DefaultModel: "Codex's default", Builtins: NewestCodex().Builtins()}
}
func (*backend) AgentModel(model string) (string, error) { return Model(model) }
func (*backend) CheckBuiltins(names []string) error      { return CheckCodexBuiltins(names) }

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

// Keys: none the app keeps; Codex signs in on its own.
func (*backend) Keys() []llm.Key {
	return []llm.Key{{Name: Name, Unlisted: true,
		Elsewhere: "the codex backend uses Codex's own sign-in: run `" + NewestCodex().LoginCommand() + "` in a terminal"}}
}

func (b *backend) MCP() (llm.MCPConfig, bool) {
	path, protocol, err := b.find()
	return mcpConfig(path, protocol), err == nil
}

// mcpConfig is Codex's MCP servers, in its own config.
func mcpConfig(path string, p Protocol) llm.MCPConfig {
	name := product.Command
	return llm.MCPConfig{
		Name: name, CLI: "Codex", Command: "codex", Missing: "its sessions don't list its tools",
		Lists: "its sessions list its tools in every folder", Note: "a new session lists its tools",
		Cache: &mcp, Path: path,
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
