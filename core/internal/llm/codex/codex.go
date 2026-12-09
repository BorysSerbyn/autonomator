// Package codex is the codex backend: headless OpenAI Codex CLI (`codex
// exec`) on its own sign-in, through the protocol of its version.
package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

// Codex is OpenAI's Codex CLI (`codex exec`) as a CLI tool, on the user's
// own Codex sign-in (`codex login`). It's isolated from the user's setup as
// far as Codex allows: neither their config.toml nor their execpolicy rules
// load, so the folder's Codex config stays off too; the folder's AGENTS.md
// is added to the instructions by the core (Codex's global one, in
// CODEX_HOME with the sign-in, still loads). The routine's MCP server is
// its only one, its tools approved up front; Codex's apps, plugins,
// subagents and browsers are off, its own tools are what builtinTools
// allows, in a sandbox read-only unless write is allowed, and nothing asks
// for approval. Codex picks a saved session's ID; otherwise nothing is
// saved (--ephemeral). From the frontmatter only `model` applies. The flags
// and output are its version's Protocol's.
type Codex struct {
	Path     string   // the codex binary
	Protocol Protocol // how its version is run; nil is the newest
}

func (b *Codex) protocol() Protocol {
	if b.Protocol == nil {
		return Protocols.Newest()
	}
	return b.Protocol
}

// Name implements CLITool.
func (*Codex) Name() string { return "codex" }

// PicksSessionID implements SessionPicker: Codex names its sessions.
func (*Codex) PicksSessionID() bool { return true }

// ErrNoCodex is FindCodex's error when there's no codex.
var ErrNoCodex = errors.New("codex backend: the `codex` CLI isn't on PATH (https://developers.openai.com/codex/cli)")

// FindCodex locates the codex binary on PATH (the login shell's too: see sysenv).
func FindCodex() (string, error) {
	p, err := exec.LookPath("codex")
	if err != nil {
		return "", ErrNoCodex
	}
	return p, nil
}

// CheckCodexBuiltins says whether builtinTools are names the codex backend
// takes (the newest implementation's).
func CheckCodexBuiltins(names []string) error {
	_, err := Protocols.Newest().AllowBuiltins(names, false)
	return err
}

// Model maps a Genkit model name ("openai/gpt-5.5") to a Codex model ID.
// Empty means Codex's default.
func Model(name string) (string, error) {
	if id, ok := llm.ModelID(name, llm.OpenAIProvider); ok {
		return id, nil
	}
	return "", fmt.Errorf("the codex backend runs only OpenAI models (%s/<model>), not %q", llm.OpenAIProvider, name)
}

func codexEffort(p Protocol, e string) (string, error) {
	if e == "" || slices.Contains(p.Efforts(), e) {
		return e, nil
	}
	return "", fmt.Errorf("effort %q isn't one Codex takes (%s)", e, strings.Join(p.Efforts(), ", "))
}

// Command implements CLITool.
func (b *Codex) Command(ctx context.Context, r llm.CLIRun) (*exec.Cmd, error) {
	p := b.protocol()
	model, err := Model(r.Model)
	if err != nil {
		return nil, err
	}
	effort, err := codexEffort(p, r.Effort)
	if err != nil {
		return nil, err
	}
	builtins, err := p.AllowBuiltins(r.BuiltinTools, r.DryRun)
	if err != nil {
		return nil, err
	}
	instructions, err := llm.WithProjectInstructions(r.System, r.Folder, p.ProjectInstructions())
	if err != nil {
		return nil, err
	}
	run := Run{
		Instructions: instructions, Builtins: builtins, MCP: r.MCP, ToolTimeout: llm.ToolCallTimeout,
		SaveSession: r.SaveSession, Model: model, Effort: effort,
	}
	if r.OutputSchema != nil {
		if run.SchemaFile, err = writeCodexSchema(r.TempDir, p.OutputSchema(r.OutputSchema)); err != nil {
			return nil, err
		}
	}
	cmd := exec.CommandContext(ctx, b.Path, p.ExecArgs(run)...)
	cmd.Env = p.ExecEnv(os.Environ(), r.MCP.Token)
	return cmd, nil
}

func writeCodexSchema(dir string, schema map[string]any) (string, error) {
	if dir == "" {
		return "", errors.New("codex: no folder for the output schema")
	}
	b, err := json.Marshal(schema)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "output-schema.json")
	return path, os.WriteFile(path, b, 0o600)
}

// Result implements CLITool: the run's events (the protocol's Events). The
// run succeeded when its turn completed with a final message.
func (b *Codex) Result(r llm.CLIRun, stdout, stderr []byte, runErr error) (*llm.Output, error) {
	p := b.protocol()
	ev := p.Events(stdout)
	out := &llm.Output{Text: ev.Final, SessionID: ev.SessionID,
		InputTokens: ev.InputTokens, CachedTokens: ev.CachedTokens, OutputTokens: ev.OutputTokens}
	if !r.SaveSession {
		out.SessionID = ""
	}
	if runErr == nil && ev.Failed == "" && ev.Completed && strings.TrimSpace(ev.Final) != "" {
		if r.OutputSchema != nil {
			v, err := p.Structured(r.OutputSchema, ev.Final)
			if err != nil {
				return out, fmt.Errorf("codex: the result isn't the JSON the routine's output schema asks for: %w", err)
			}
			out.Structured = v
		}
		return out, nil
	}
	msg := ev.Failed
	if msg == "" {
		msg = ev.LastError
	}
	if msg == "" {
		msg = p.StderrError(string(stderr))
	}
	switch {
	case msg == "" && runErr != nil:
		msg = runErr.Error()
	case msg == "" && ev.Completed:
		msg = "the run ended without a final message"
	case msg == "":
		msg = "the run ended before its turn completed"
	}
	return out, p.RunError(msg)
}

// CodexLoginStatus runs p's login status check on the codex at path: "" when
// it's signed in, else why not (tests replace it).
var CodexLoginStatus = func(ctx context.Context, path string, p Protocol) (problem string, err error) {
	out, err := exec.CommandContext(ctx, path, p.LoginStatusArgs()...).CombinedOutput()
	var exit *exec.ExitError
	if err == nil || errors.As(err, &exit) {
		return p.LoginProblem(string(out), err == nil), nil
	}
	return "", err
}

// RunCodex runs the codex at path with args, returning what it printed
// (tests replace it: they never run the real codex).
var RunCodex = func(ctx context.Context, path string, args ...string) ([]byte, error) {
	return llm.RunCLI(ctx, "codex", path, args...)
}

// Name is the backend's llm.backend value.
const Name = "codex"

// backend is the codex backend: OpenAI's Codex CLI on its own sign-in.
type backend struct {
	llm.Unsupported
	env llm.Env
}

// New is the codex backend on e.
func New(e llm.Env) llm.Backend { return &backend{env: e} }

// login and mcp keep whether Codex is signed in and has the app's MCP
// server a minute: each check runs codex.
var login, mcp llm.Cache

func (b *backend) find() (string, Protocol, error) {
	return llm.FindCLI(b.env, FindCodex, Protocols.At)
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
	return llm.Info{Experimental: true, ModelProviders: []string{llm.OpenAIProvider}, DefaultModel: "Codex's default", Builtins: Protocols.Newest().Builtins()}
}
func (*backend) AgentModel(model string) (string, error) { return Model(model) }
func (*backend) CheckBuiltins(names []string) error      { return CheckCodexBuiltins(names) }

func (b *backend) Ready() (string, string) {
	path, protocol, err := b.find()
	if err != nil {
		return llm.CLIProblem("Codex", err, ErrNoCodex, "Codex isn't installed (no codex command found): install it from "+
			"https://developers.openai.com/codex/cli and sign in to it with `"+Protocols.Newest().LoginCommand()+"`"), ""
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
		Elsewhere: "the codex backend uses Codex's own sign-in: run `" + Protocols.Newest().LoginCommand() + "` in a terminal"}}
}

func (b *backend) MCP() (llm.MCPConfig, bool) {
	path, protocol, err := b.find()
	return mcpConfig(path, protocol), err == nil
}

// mcpConfig is Codex's MCP servers, in its own config.
func mcpConfig(path string, p Protocol) llm.MCPConfig {
	name := product.Command
	run := func(ctx context.Context, args []string) error {
		_, err := RunCodex(ctx, path, args...)
		return err
	}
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
		Remove: func(ctx context.Context) error { return run(ctx, p.MCPRemoveArgs(name)) },
		Add:    func(ctx context.Context, command []string) error { return run(ctx, p.MCPAddArgs(name, command)) },
	}
}
