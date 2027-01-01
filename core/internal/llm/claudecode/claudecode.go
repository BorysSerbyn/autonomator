package claudecode

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type ClaudeCode struct {
	Path       string
	OAuthToken string
	Protocol   Protocol
}

func (b *ClaudeCode) protocol() Protocol {
	if b.Protocol == nil {
		return Protocols.Newest()
	}
	return b.Protocol
}

func (*ClaudeCode) Name() string { return "claude-code" }

var ErrNoClaude error = &llm.NotInstalledError{Text: "claude-code backend: the `claude` CLI isn't on PATH (https://claude.com/claude-code)"}

func FindClaude() (string, error) {
	for _, p := range append([]string{"claude"}, claudeInstalls()...) {
		if p, err := exec.LookPath(p); err == nil {
			return p, nil
		}
	}
	return "", ErrNoClaude
}

func (b *ClaudeCode) Command(ctx context.Context, r llm.CLIRun) (*exec.Cmd, error) {
	model, err := ClaudeModel(r.Model)
	if err != nil {
		return nil, err
	}
	if err := llm.CheckEffort("Claude Code", able{}, r.Effort); err != nil {
		return nil, err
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

func CheckClaudeBuiltins(names []string) error {
	_, err := claudeBuiltins(Protocols.Newest().Builtins(), names, false)
	return err
}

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
		Text: res.Text, Model: res.Model, InputTokens: res.InputTokens, OutputTokens: res.OutputTokens,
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

func ClaudeModel(name string) (string, error) {
	if id, ok := llm.ModelID(name, llm.AnthropicProvider); ok {
		return id, nil
	}
	return "", fmt.Errorf("only Claude models run on Claude Code, not %q", name)
}

const Name = "claude-code"

const TokenKey = "claude-code-oauth-token"

var Run = func(ctx context.Context, path string, args ...string) error {
	_, err := llm.RunCLI(ctx, "claude", path, args...)
	return err
}

type backend struct {
	llm.Unsupported
	env llm.Env
}

func New(e llm.Env) llm.Backend { return &backend{env: e} }

func (b *backend) find() (*llm.InstalledCLI, Protocol, error) {
	return llm.FindCLI(&b.env, FindClaude, Protocols)
}

func (b *backend) CLI() *llm.InstalledCLI {
	_, _, _ = b.find()
	return b.env.KnownCLI
}

func (b *backend) claudeCode() (*ClaudeCode, error) {
	is, protocol, err := b.find()
	if err != nil {
		return nil, err
	}
	token, err := b.Keys()[0].Stored(b.env.Secrets)
	if err != nil {
		return nil, fmt.Errorf("can't read the Claude Code token: %w", err)
	}
	return &ClaudeCode{Path: is.Path, OAuthToken: token, Protocol: protocol}, nil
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
	return llm.Info{Title: "Claude Code", RunsOn: "Your Claude plan", About: "Runs on your Claude plan.", Description: "Claude Code on your Claude subscription",
		Models: []string{"opus", "sonnet", "haiku"}, DefaultModel: "Claude Code's default", Builtins: Protocols.Newest().Builtins()}
}
func (*backend) Able() llm.Able     { return able{} }
func (*backend) Usage() usage.Meter { return usage.PlanMeter{} }

type able struct{ llm.AbleToRunAll }

func (able) RunsOn(model string) (string, error) { return ClaudeModel(model) }

func (able) Efforts() []string { return []string{"low", "medium", "high", "xhigh", "max"} }

func (able) CheckBuiltins(names []string, fixed llm.Fixed) error {
	return cmp.Or(CheckClaudeBuiltins(names), Protocols.Newest().Builtins().CheckFixed(names, fixed))
}

func (b *backend) Ready() (said.Text, string) {
	if _, err := b.claudeCode(); err != nil {
		return llm.CLIProblem("Claude Code", err, ErrNoClaude, "claude", "https://claude.com/claude-code"), ""
	}
	return said.Text{}, ""
}

func (b *backend) SignedOut(ctx context.Context) said.Text {
	cc, err := b.claudeCode()
	if err != nil {
		return said.Text{}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if in, err := SignedIn(ctx, cc); err != nil || in {
		return said.Text{}
	}
	return said.T("Claude Code isn't signed in")
}

var SignedIn = func(ctx context.Context, cc *ClaudeCode) (bool, error) {
	cmd := exec.CommandContext(ctx, cc.Path, cc.protocol().SignedInArgs()...)
	cmd.Env = cc.env()
	out, err := cmd.Output()
	if exit := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exit) {
		return false, err
	}
	return cc.protocol().SignedIn(out)
}

func (b *backend) SignsIn(ctx context.Context, says io.Writer) error {
	is, protocol, err := b.find()
	if err != nil {
		return err
	}
	return llm.SignsInWith(ctx, says, is.Path, os.Environ(), protocol.SignInArgs()...)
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
	is, protocol, err := b.find()
	if err != nil {
		return llm.MCPConfig{}, false
	}
	return mcpConfig(is.Path, protocol, product.Command), true
}

func mcpConfig(path string, p Protocol, name string) llm.MCPConfig {
	return llm.MCPConfig{
		Name: name, CLI: "Claude Code", Command: "claude", Missing: "/mcp doesn't list it",
		Lists: "/mcp lists it in every folder", Note: "/mcp lists it; a running session needs a restart",
		Server: func(context.Context) (llm.MCPServer, bool, error) { return p.MCPServer(name) },
		Remove: func(ctx context.Context) error { return Run(ctx, path, p.MCPRemoveArgs(name)...) },
		Add: func(ctx context.Context, r llm.MCPRegistration) error {
			return Run(ctx, path, p.MCPAddArgs(name, r)...)
		},
	}
}

func StatusLine(e llm.Env) (statusline.Format, error) {
	if _, protocol, err := (&backend{env: e}).find(); err == nil {
		return protocol.StatusLine()
	}
	return Protocols.Newest().StatusLine()
}

func UninstallStatusLine(e llm.Env) error {
	formats := ClaudeStatusLineFormats()
	if f, err := StatusLine(e); err == nil {
		formats = append([]statusline.Format{f}, formats...)
	}
	for _, f := range formats {
		if ok, err := statusline.Installed(f); err != nil || !ok {
			continue
		}
		return statusline.Uninstall(f)
	}
	return nil
}

const justReset = 5 * time.Minute

var planLimit = regexp.MustCompile(`(?i)you've hit your (session|5-hour|weekly) limit(?:\s*·\s*resets\s+(.+))?`)

func planLimitError(msg string, now time.Time) *llm.PlanLimitError {
	m := planLimit.FindStringSubmatch(msg)
	if m == nil {
		return nil
	}
	window := "session"
	if strings.EqualFold(m[1], "weekly") {
		window = "weekly"
	}
	return &llm.PlanLimitError{Window: window, ResetsAt: nextReset(strings.TrimSpace(m[2]), now.Add(-justReset)), Message: strings.TrimSpace(msg)}
}

func nextReset(text string, after time.Time) time.Time {
	text = strings.TrimSpace(strings.TrimRight(text, ".)"))
	if i := strings.Index(text, " ("); i >= 0 {
		text = text[:i]
	}
	text = strings.Replace(text, " at ", " ", 1)
	after = after.Local()
	at := func(t time.Time, y int, mo time.Month, d int) time.Time {
		return time.Date(y, mo, d, t.Hour(), t.Minute(), 0, 0, time.Local)
	}
	clock := func(s string) (time.Time, bool) {
		for _, layout := range []string{"3:04pm", "3pm"} {
			if t, err := time.Parse(layout, strings.ToLower(s)); err == nil {
				return at(t, after.Year(), after.Month(), after.Day()), true
			}
		}
		return time.Time{}, false
	}
	if r, ok := clock(text); ok {
		if !r.After(after) {
			r = r.AddDate(0, 0, 1)
		}
		return r
	}
	if day, rest, ok := strings.Cut(text, " "); ok {
		if r, ok := clock(rest); ok {
			for wd := range 7 {
				if strings.EqualFold(day, time.Weekday(wd).String()[:3]) {
					r = r.AddDate(0, 0, (wd-int(after.Weekday())+7)%7)
					if !r.After(after) {
						r = r.AddDate(0, 0, 7)
					}
					return r
				}
			}
		}
	}
	for _, layout := range []string{"Jan 2 3:04pm", "Jan 2 3pm"} {
		if t, err := time.Parse(layout, text); err == nil {
			r := at(t, after.Year(), t.Month(), t.Day())
			if !r.After(after) {
				r = r.AddDate(1, 0, 0)
			}
			return r
		}
	}
	return time.Time{}
}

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
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := llm.RunInGroup(cmd); err != nil {
		return nil, fmt.Errorf("claude /usage: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return b.protocol().UsageReport(out.Bytes())
}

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
