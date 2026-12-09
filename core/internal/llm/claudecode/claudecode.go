// Package claudecode is the claude-code backend: headless Claude Code
// (`claude -p`) on the Claude plan, through the protocol of its version.
package claudecode

import (
	"bufio"
	"bytes"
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
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

// ClaudeCode is the Claude Code CLI (`claude -p`) as a CLI tool, on the
// user's Claude subscription. It's isolated from the user's own setup: no
// settings, hooks, plugins, skills or memory, a replaced system prompt, and
// restricted mode. Its tools are the routine's MCP server and the built-ins
// the routine allows. The session is saved only under the ID the core
// picks. The folder's CLAUDE.md is added to the system prompt by the core
// (Claude Code's own loading would bring the folder's settings and hooks).
// From the frontmatter only `model` applies.
type ClaudeCode struct {
	Path string // the claude binary
	// OAuthToken, if set, is passed as CLAUDE_CODE_OAUTH_TOKEN (from
	// `claude setup-token`); otherwise Claude Code uses its own login.
	OAuthToken string
	// Protocol is how this Claude Code's version is run; nil is the newest.
	Protocol Protocol
}

func (b *ClaudeCode) protocol() Protocol {
	if b.Protocol == nil {
		return Protocols.Newest()
	}
	return b.Protocol
}

// Name implements CLITool.
func (*ClaudeCode) Name() string { return "claude-code" }

// ErrNoClaude is FindClaude's error when there's no claude.
var ErrNoClaude = errors.New("claude-code backend: the `claude` CLI isn't on PATH (https://claude.com/claude-code)")

// FindClaude locates the claude binary on PATH (the login shell's too: see
// sysenv), else where its installer puts it on this OS.
func FindClaude() (string, error) {
	for _, p := range append([]string{"claude"}, claudeInstalls()...) {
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
	_, err := claudeBuiltins(Protocols.Newest().Builtins(), names, false)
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

func (b *ClaudeCode) env() []string { return b.protocol().RunEnv(os.Environ(), b.OAuthToken) }

// ClaudeModel maps a Genkit model name ("anthropic/claude-sonnet-5-5") to a
// Claude Code model ID. Empty means Claude Code's default.
func ClaudeModel(name string) (string, error) {
	if id, ok := llm.ModelID(name, llm.AnthropicProvider); ok {
		return id, nil
	}
	return "", fmt.Errorf("the claude-code backend runs only Claude models, not %q", name)
}

// Name is the backend's llm.backend value.
const Name = "claude-code"

// TokenKey holds an optional `claude setup-token` token (otherwise Claude
// Code's own login is used).
const TokenKey = "claude-code-oauth-token"

// Run runs the claude at path with args. Tests replace it: they never run
// the real claude.
var Run = func(ctx context.Context, path string, args ...string) error {
	_, err := llm.RunCLI(ctx, "claude", path, args...)
	return err
}

// backend is the claude-code backend: Claude Code on the Claude plan.
type backend struct {
	llm.Unsupported
	env llm.Env
}

// New is the claude-code backend on e.
func New(e llm.Env) llm.Backend { return &backend{env: e} }

func (b *backend) find() (string, Protocol, error) {
	return llm.FindCLI(b.env, FindClaude, Protocols.At)
}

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
	return llm.Info{ModelProviders: []string{llm.AnthropicProvider}, DefaultModel: "Claude Code's default", Builtins: Protocols.Newest().Builtins()}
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
	return Protocols.Newest().StatusLine()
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

var planLimit = regexp.MustCompile(`(?i)you've hit your (session|weekly) limit(?:\s*·\s*resets\s+(.+))?`)

// planLimitError reads a plan-limit message, or returns nil for any other
// (Claude Code 2.1.331's wording: claudeCode2_1_331.PlanLimit).
func planLimitError(msg string, now time.Time) *llm.PlanLimitError {
	m := planLimit.FindStringSubmatch(msg)
	if m == nil {
		return nil
	}
	return &llm.PlanLimitError{Window: strings.ToLower(m[1]), ResetsAt: resetTime(strings.TrimSpace(m[2]), now), Message: strings.TrimSpace(msg)}
}

// resetTime reads Claude Code's reset time ("3:45pm", "3pm", "Mon 12:00am",
// "Nov 23 4pm") as the next such moment after now, local time; zero when it
// can't.
func resetTime(text string, now time.Time) time.Time {
	text = strings.TrimSpace(strings.TrimRight(text, ".)"))
	if i := strings.Index(text, " ("); i >= 0 { // e.g. "3pm (Europe/London)"
		text = text[:i]
	}
	now = now.Local()
	at := func(t time.Time, y int, mo time.Month, d int) time.Time {
		return time.Date(y, mo, d, t.Hour(), t.Minute(), 0, 0, time.Local)
	}
	clock := func(s string) (time.Time, bool) {
		for _, layout := range []string{"3:04pm", "3pm"} {
			if t, err := time.Parse(layout, strings.ToLower(s)); err == nil {
				return at(t, now.Year(), now.Month(), now.Day()), true
			}
		}
		return time.Time{}, false
	}
	if r, ok := clock(text); ok {
		if !r.After(now) {
			r = r.AddDate(0, 0, 1)
		}
		return r
	}
	if day, rest, ok := strings.Cut(text, " "); ok {
		if r, ok := clock(rest); ok {
			for wd := range 7 {
				if strings.EqualFold(day, time.Weekday(wd).String()[:3]) {
					r = r.AddDate(0, 0, (wd-int(now.Weekday())+7)%7)
					if !r.After(now) {
						r = r.AddDate(0, 0, 7)
					}
					return r
				}
			}
		}
	}
	for _, layout := range []string{"Jan 2 3:04pm", "Jan 2 3pm"} {
		if t, err := time.Parse(layout, text); err == nil {
			r := at(t, now.Year(), t.Month(), t.Day())
			if !r.After(now) {
				r = r.AddDate(1, 0, 0)
			}
			return r
		}
	}
	return time.Time{}
}

// PlanUsage asks Claude Code for the plan's usage (the protocol's UsageArgs).
func (b *ClaudeCode) PlanUsage(ctx context.Context) ([]usage.Limit, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", product.Command+"-usage-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	cmd := exec.CommandContext(ctx, b.Path, b.protocol().UsageArgs()...)
	cmd.Dir, cmd.Env = dir, b.env()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	var out []byte
	err = llm.RunInGroup(cmd, func() (err error) {
		out, err = cmd.Output()
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("claude /usage: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return b.protocol().UsageReport(out)
}

// parseUsageReport reads the usage report's limit rows out of stream-json
// output (Claude Code 2.1.331's: claudeCode2_1_331.UsageReport), by kind; unknown fields and kinds are left alone.
func parseUsageReport(stream []byte) ([]usage.Limit, error) {
	sc := bufio.NewScanner(bytes.NewReader(stream))
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var line struct {
			UsageReport *struct {
				RateLimits struct {
					Limits []struct {
						Kind     string   `json:"kind"`
						Percent  *float64 `json:"percent"`
						ResetsAt string   `json:"resets_at"`
						Scope    *struct {
							Model *struct {
								DisplayName string `json:"display_name"`
							} `json:"model"`
						} `json:"scope"`
					} `json:"limits"`
				} `json:"rate_limits"`
			} `json:"usage_report"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil || line.UsageReport == nil {
			continue
		}
		var limits []usage.Limit
		for _, l := range line.UsageReport.RateLimits.Limits {
			at, err := time.Parse(time.RFC3339Nano, l.ResetsAt)
			if l.Percent == nil || err != nil {
				continue
			}
			u := usage.Limit{Kind: l.Kind, Percent: *l.Percent, ResetsAt: at}
			if l.Scope != nil && l.Scope.Model != nil {
				u.Model = l.Scope.Model.DisplayName
			}
			limits = append(limits, u)
		}
		for _, l := range limits {
			if l.Kind == "session" || l.Kind == "weekly_all" {
				return limits, nil
			}
		}
		return nil, usage.Unreadable("claude /usage gave a usage report without a 5-hour or weekly limit this app can read (its format may have changed)")
	}
	return nil, usage.Unreadable("claude /usage gave no usage report (it needs Claude Code signed in with your claude.ai account)")
}
