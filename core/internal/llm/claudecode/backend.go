// Package claudecode is the claude-code backend: headless Claude Code
// (`claude -p`) on the Claude plan, through the protocol of its version.
package claudecode

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

// Name is the backend's llm.backend value.
const Name = "claude-code"

// TokenKey holds an optional `claude setup-token` token (otherwise Claude
// Code's own login is used).
const TokenKey = "claude-code-oauth-token"

// Run runs the claude at path with args. Tests replace it: they never run
// the real claude.
var Run = func(ctx context.Context, path string, args ...string) error {
	out, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("claude %s: %v: %s", strings.Join(args[:min(2, len(args))], " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// backend is the claude-code backend: Claude Code on the Claude plan.
type backend struct {
	llm.Unsupported
	env llm.Env
}

// New is the claude-code backend on e.
func New(e llm.Env) llm.Backend { return &backend{env: e} }

// find is the installed Claude Code: its binary, and the protocol for its version.
func (b *backend) find() (string, Protocol, error) {
	return llm.FindCLI(b.env, FindClaude, At)
}

// claudeCode is the claude CLI, with the `claude setup-token` token when
// one is stored.
func (b *backend) claudeCode() (*ClaudeCode, error) {
	path, protocol, err := b.find()
	if err != nil {
		return nil, err
	}
	token, err := b.Keys()[0].Stored(b.env.Secrets)
	if err != nil {
		return nil, fmt.Errorf("can't read the Claude Code token: %w", err)
	}
	return &ClaudeCode{Path: path, OAuthToken: token, Protocol: protocol}, nil
}

func (*backend) Name() string { return Name }

func (b *backend) New() (llm.Runner, error) {
	cc, err := b.claudeCode()
	if err != nil {
		return nil, err
	}
	return &llm.CLI{Tool: cc}, nil
}

func (*backend) Info() llm.Info {
	return llm.Info{ModelProviders: []string{llm.AnthropicProvider}, DefaultModel: "Claude Code's default", Builtins: NewestClaudeCode().Builtins()}
}
func (*backend) AgentModel(model string) (string, error) { return ClaudeModel(model) }
func (*backend) CheckBuiltins(names []string) error      { return CheckClaudeBuiltins(names) }
func (*backend) Usage() string                           { return usage.KindPlan }

func (b *backend) Ready() (string, string) {
	if _, _, err := b.find(); err != nil {
		return llm.CLIProblem("Claude Code", err, ErrNoClaude, "Claude Code isn't installed (no claude command found): install it from "+
			"https://claude.com/claude-code and sign in to it"), ""
	}
	return "", ""
}

func (b *backend) PlanUsage(ctx context.Context) ([]usage.Limit, error) {
	cc, err := b.claudeCode()
	if err != nil {
		return nil, err
	}
	return cc.PlanUsage(ctx)
}

func (*backend) Keys() []llm.Key {
	return []llm.Key{{Name: Name, Kind: "token", Key: TokenKey, Label: "the token printed by `claude setup-token`", Optional: true}}
}

func (b *backend) MCP() (llm.MCPConfig, bool) {
	path, protocol, err := b.find()
	return mcpConfig(path, protocol, product.Command), err == nil
}

// mcpConfig is Claude Code's user-scope MCP servers, and the one named name.
func mcpConfig(path string, p Protocol, name string) llm.MCPConfig {
	return llm.MCPConfig{
		Name: name, CLI: "Claude Code", Command: "claude", Missing: "/mcp doesn't list it",
		Lists: "/mcp lists it in every folder", Note: "/mcp lists it; a running session needs a restart",
		Server: func(context.Context) (llm.MCPServer, bool, error) { return p.MCPServer(name) },
		Remove: func(ctx context.Context) error { return Run(ctx, path, p.MCPRemoveArgs(name)...) },
		Add: func(ctx context.Context, command []string) error {
			return Run(ctx, path, p.MCPAddArgs(name, command)...)
		},
	}
}

// StatusLine is where the installed Claude Code keeps its status line; the
// newest implementation's place when Claude Code can't say (it's gone, or
// too old): where it is doesn't depend on running claude.
func StatusLine(e llm.Env) (statusline.Format, error) {
	if _, protocol, err := (&backend{env: e}).find(); err == nil {
		return protocol.StatusLine()
	}
	return NewestClaudeCode().StatusLine()
}

// UninstallStatusLine puts back the status line I had before the app
// wrapped it, wherever a Claude Code version keeps it: the installed one's
// first, then every other implementation's.
func UninstallStatusLine(e llm.Env) error {
	formats := ClaudeStatusLineFormats()
	if f, err := StatusLine(e); err == nil {
		formats = append([]statusline.Format{f}, formats...)
	}
	for _, f := range formats {
		if ok, err := statusline.Installed(f); err != nil || !ok {
			continue
		}
		return statusline.Uninstall(f, e.StatusLine)
	}
	return nil
}
