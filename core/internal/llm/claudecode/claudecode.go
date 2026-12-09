package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

// ClaudeCode is the Claude Code CLI (`claude -p`) as a CLI tool, so
// routines run on the user's Claude subscription.
//
// It's isolated from the user's own setup: no settings, hooks, plugins or
// skills, a replaced system prompt, no memory features, and restricted mode
// (file tools confined to the working folder). The routine's MCP server is its
// only tool source, plus the built-in tools the routine allows explicitly. The
// session is saved only under the ID the core picks (otherwise nothing is
// saved, so runs stay out of my own Claude Code sessions). A routine's folder
// contributes its CLAUDE.md, which the core reads and adds to the system
// prompt: Claude Code's own loading would bring the folder's settings and
// hooks too. From the frontmatter only `model` applies; `config` (max_tokens,
// ...) doesn't.
type ClaudeCode struct {
	// Path is the claude binary.
	Path string
	// OAuthToken, if set, is passed as CLAUDE_CODE_OAUTH_TOKEN (from
	// `claude setup-token`); otherwise Claude Code uses its own login.
	OAuthToken string
	// Protocol is how this Claude Code's version is run (At); nil
	// is the newest.
	Protocol Protocol
}

func (b *ClaudeCode) protocol() Protocol {
	if b.Protocol == nil {
		return NewestClaudeCode()
	}
	return b.Protocol
}

// Name implements CLITool.
func (*ClaudeCode) Name() string { return "claude-code" }

// ErrNoClaude is FindClaude's error when there's no claude.
var ErrNoClaude = errors.New("claude-code backend: the `claude` CLI isn't on PATH (https://claude.com/claude-code)")

// FindClaude locates the claude binary on PATH (which includes the user's
// login-shell PATH, whoever started the command: see sysenv), else where
// its installer puts it on this OS without always adding it to PATH.
func FindClaude() (string, error) {
	p, err := exec.LookPath("claude")
	if err == nil {
		return p, nil
	}
	for _, p := range claudeInstalls() {
		if p, err := exec.LookPath(p); err == nil {
			return p, nil
		}
	}
	return "", ErrNoClaude
}

// Command implements CLITool.
func (b *ClaudeCode) Command(ctx context.Context, r llm.CLIRun) (*exec.Cmd, error) {
	model, err := ClaudeModel(r.Model)
	if err != nil {
		return nil, err
	}
	if r.Effort == "none" {
		return nil, errors.New(`effort "none" (no thinking) is only supported by the api backend on an OpenAI-compatible API; Claude Code takes low, medium, high, xhigh or max`)
	}
	builtins, err := claudeBuiltins(b.protocol().Builtins(), r.BuiltinTools, r.DryRun)
	if err != nil {
		return nil, err
	}
	system, err := llm.WithProjectInstructions(r.System, r.Folder, b.protocol().ProjectInstructions())
	if err != nil {
		return nil, err
	}
	run := ClaudeRun{
		System: system, Builtins: builtins, MCP: r.MCP, ToolTimeout: llm.ToolCallTimeout,
		MaxTurns: r.MaxTurns, Model: model, Effort: r.Effort,
	}
	if r.OutputSchema != nil {
		schema, err := json.Marshal(r.OutputSchema)
		if err != nil {
			return nil, err
		}
		run.Schema = string(schema)
	}
	if r.SaveSession {
		run.SessionID = r.SessionID
	}
	args := b.protocol().RunArgs(run)
	cmd := exec.CommandContext(ctx, b.Path, args...)
	cmd.Env = b.env()
	return cmd, nil
}

var builtinNameRE = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)

// claudeBuiltins validates the routine's built-in tool names and, in a dry
// run, keeps only the read-only ones: built-ins run inside Claude Code, where
// the gateway can't intercept them.
func claudeBuiltins(set *llm.BuiltinSet, names []string, dryRun bool) ([]string, error) {
	var out []string
	for _, n := range names {
		if !builtinNameRE.MatchString(n) {
			return nil, fmt.Errorf("builtinTools: %q isn't a Claude Code tool name (e.g. Read, Grep, Bash)", n)
		}
		if dryRun && !set.ReadOnly(n) {
			continue
		}
		out = append(out, n)
	}
	return out, nil
}

// CheckClaudeBuiltins says whether builtinTools are names the claude-code
// backend takes (Claude Code's tool names: the form is all any version checks).
func CheckClaudeBuiltins(names []string) error {
	_, err := claudeBuiltins(NewestClaudeCode().Builtins(), names, false)
	return err
}

// Result implements CLITool: Claude Code's `--output-format json` result.
func (b *ClaudeCode) Result(_ llm.CLIRun, stdout, stderr []byte, runErr error) (*llm.Output, error) {
	res, err := b.protocol().Result(stdout)
	if err != nil {
		msg := strings.TrimSpace(string(stderr) + "\n" + string(stdout))
		if limit := b.protocol().PlanLimit(msg, time.Now()); limit != nil {
			return nil, limit
		}
		if runErr != nil {
			return nil, fmt.Errorf("claude: %w: %s", runErr, msg)
		}
		return nil, fmt.Errorf("claude: unreadable output: %s", msg)
	}
	out := &llm.Output{
		Text: res.Text, InputTokens: res.InputTokens, OutputTokens: res.OutputTokens,
		CachedTokens: res.CachedTokens, Structured: res.Structured,
	}
	if res.IsError || runErr != nil {
		msg := res.Text
		if msg == "" {
			msg = res.Subtype
		}
		if limit := b.protocol().PlanLimit(msg, time.Now()); limit != nil {
			return out, limit
		}
		msg += b.protocol().SignInHint(msg)
		return out, fmt.Errorf("claude: %s", msg)
	}
	return out, nil
}

// env is the caller's environment as this Claude Code's runs take it.
func (b *ClaudeCode) env() []string { return b.protocol().RunEnv(os.Environ(), b.OAuthToken) }

// ClaudeModel maps a Genkit model name ("anthropic/claude-sonnet-5-5") to a
// Claude Code model ID. Empty means Claude Code's default.
func ClaudeModel(name string) (string, error) {
	if name == "" {
		return "", nil
	}
	provider, id, ok := strings.Cut(name, "/")
	if !ok {
		return name, nil
	}
	if provider != llm.AnthropicProvider {
		return "", fmt.Errorf("the claude-code backend runs only Claude models, not %q", name)
	}
	return id, nil
}
