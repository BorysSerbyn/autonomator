package claudecode

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type claudeCode2_1_331 struct{}

func (claudeCode2_1_331) Since() llm.Version { return llm.MustVersion("2.1.331") }

func (claudeCode2_1_331) RunArgs(r ClaudeRun) []string {
	mcpConfig, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
		r.MCP.Name: map[string]any{
			"type": "http", "url": r.MCP.URL,
			"headers": map[string]string{"Authorization": "Bearer " + r.MCP.Token},
			"timeout": r.ToolTimeout.Milliseconds(),
		},
	}})
	args := []string{
		"-p", "--output-format", "json",
		"--system-prompt", r.System,
		"--tools", strings.Join(r.Builtins, ","),
		"--strict-mcp-config", "--mcp-config", string(mcpConfig),
		"--allowedTools", strings.Join(append([]string{"mcp__" + r.MCP.Name}, r.Builtins...), ","),
		"--permission-mode", "dontAsk",
		"--setting-sources", "",
		"--restricted",
		"--disable-slash-commands",
		"--no-chrome",
		"--max-turns", fmt.Sprint(r.MaxTurns),
	}
	if r.Schema != "" {
		args = append(args, "--json-schema", r.Schema)
	}
	if r.SessionID != "" {
		args = append(args, "--session-id", r.SessionID)
	} else {
		args = append(args, "--no-session-persistence")
	}
	if r.Model != "" {
		args = append(args, "--model", r.Model)
	}
	if r.Effort != "" {
		args = append(args, "--effort", r.Effort)
	}
	return args
}

func (claudeCode2_1_331) RunEnv(base []string, oauthToken string) []string {
	var env []string
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN",
			"CLAUDE_CODE_DISABLE_AUTO_MEMORY", "CLAUDE_CODE_DISABLE_ORG_MEMORY":
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1", "CLAUDE_CODE_DISABLE_ORG_MEMORY=1")
	if oauthToken != "" {
		env = append(env, "CLAUDE_CODE_OAUTH_TOKEN="+oauthToken)
	}
	return env
}

func (claudeCode2_1_331) Result(stdout []byte) (ClaudeResult, error) {
	var res struct {
		Result     string `json:"result"`
		Structured any    `json:"structured_output"`
		IsError    bool   `json:"is_error"`
		Subtype    string `json:"subtype"`
		Usage      struct {
			InputTokens              int `json:"input_tokens"`
			OutputTokens             int `json:"output_tokens"`
			CacheReadInputTokens     int `json:"cache_read_input_tokens"`
			CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
		Models map[string]struct {
			InputTokens              int `json:"inputTokens"`
			CacheReadInputTokens     int `json:"cacheReadInputTokens"`
			CacheCreationInputTokens int `json:"cacheCreationInputTokens"`
		} `json:"modelUsage"`
	}
	if err := json.Unmarshal(stdout, &res); err != nil {
		return ClaudeResult{}, err
	}
	model, most := "", -1
	for _, name := range slices.Sorted(maps.Keys(res.Models)) {
		of := res.Models[name]
		if read := of.InputTokens + of.CacheReadInputTokens + of.CacheCreationInputTokens; read > most {
			model, most = name, read
		}
	}
	u := res.Usage
	return ClaudeResult{
		Text: res.Result, Model: model, Structured: res.Structured, IsError: res.IsError, Subtype: res.Subtype,
		InputTokens:  u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens,
		OutputTokens: u.OutputTokens, CachedTokens: u.CacheReadInputTokens,
	}, nil
}

func (claudeCode2_1_331) UsageArgs() []string {
	return []string{"-p", "/usage", "--output-format", "stream-json", "--verbose", "--no-session-persistence",
		"--setting-sources", "", "--strict-mcp-config", "--tools", "", "--restricted"}
}

func (claudeCode2_1_331) UsageReport(stdout []byte) ([]usage.Limit, error) {
	return parseUsageReport(stdout)
}

func (claudeCode2_1_331) MCPAddArgs(name string, r llm.MCPRegistration) []string {
	entry, _ := json.Marshal(map[string]any{"type": "http", "url": r.URL, "headersHelper": r.Helper, "timeout": llm.ToolCallTimeout.Milliseconds()})
	return []string{"mcp", "add-json", "--scope", "user", name, string(entry)}
}

func (claudeCode2_1_331) MCPRemoveArgs(name string) []string {
	return []string{"mcp", "remove", "--scope", "user", name}
}

var claudeBuiltins2_1_331 = llm.BuiltinSet{Open: true, Tools: []llm.BuiltinTool{
	{Name: "Read", Allows: "reading files", ReadOnly: true},
	{Name: "Glob", Allows: "finding files by name pattern", ReadOnly: true},
	{Name: "Grep", Allows: "searching file contents", ReadOnly: true},
	{Name: "WebSearch", Allows: "searching the web", ReadOnly: true, WebOnly: true},
	{Name: "WebFetch", Allows: "fetching a web page", ReadOnly: true, WebOnly: true},
	{Name: "Bash", Allows: "running shell commands"},
	{Name: "Edit", Allows: "changing files"},
	{Name: "Write", Allows: "creating and overwriting files"},
}}

func (claudeCode2_1_331) ProjectInstructions() string { return "CLAUDE.md" }
func (claudeCode2_1_331) Builtins() *llm.BuiltinSet   { return &claudeBuiltins2_1_331 }

func (claudeCode2_1_331) MCPServer(name string) (llm.MCPServer, bool, error) {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return llm.MCPServer{}, false, err
		}
		dir = home
	}
	b, err := os.ReadFile(filepath.Join(dir, ".claude.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return llm.MCPServer{}, false, nil
	}
	if err != nil {
		return llm.MCPServer{}, false, err
	}
	var cfg struct {
		MCPServers map[string]struct {
			Type          string `json:"type"`
			URL           string `json:"url"`
			HeadersHelper string `json:"headersHelper"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return llm.MCPServer{}, false, fmt.Errorf("reading Claude Code's config: %w", err)
	}
	s, ok := cfg.MCPServers[name]
	if s.Type != "http" {
		s.URL = ""
	}
	return llm.MCPServer{URL: s.URL, Helper: s.HeadersHelper}, ok, nil
}

func (claudeCode2_1_331) PlanLimit(msg string, now time.Time) *llm.PlanLimitError {
	return planLimitError(msg, now)
}

func (claudeCode2_1_331) SignInHint(msg string) string {
	msg = strings.ToLower(msg)
	if !strings.Contains(msg, "log in") && !strings.Contains(msg, "login") {
		return ""
	}
	return " (sign in by running `claude` once, or store a `claude setup-token` token with `" + product.Command + " auth login claude-code`)"
}

func (claudeCode2_1_331) SignInArgs() []string { return []string{"auth", "login"} }

func (claudeCode2_1_331) SignedInArgs() []string { return []string{"auth", "status", "--json"} }

func (claudeCode2_1_331) SignedIn(stdout []byte) (bool, error) {
	var is struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	if err := json.Unmarshal(stdout, &is); err != nil || is.LoggedIn == nil {
		return false, errors.New("claude auth status: no loggedIn in its answer")
	}
	return *is.LoggedIn, nil
}

func (claudeCode2_1_331) StatusLine() (statusline.Format, error) {
	path := ""
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		path = filepath.Join(dir, "settings.json")
	} else {
		home, err := os.UserHomeDir()
		if err != nil {
			return statusline.Format{}, err
		}
		path = filepath.Join(home, ".claude", "settings.json")
	}
	return statusline.Format{SettingsPath: path, Key: "statusLine", Type: "command", TypeField: "type", CommandField: "command"}, nil
}

func (claudeCode2_1_331) StatusLineUsage(input []byte) (usage.Windows, error) {
	var in struct {
		RateLimits struct {
			FiveHour *statusWindow `json:"five_hour"`
			SevenDay *statusWindow `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return usage.Windows{}, fmt.Errorf("status line input: %w", err)
	}
	return usage.Windows{Session: in.RateLimits.FiveHour.window(), Weekly: in.RateLimits.SevenDay.window()}, nil
}

type statusWindow struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       *int64   `json:"resets_at"`
}

func (s *statusWindow) window() *usage.PlanWindow {
	if s == nil || s.UsedPercentage == nil || s.ResetsAt == nil {
		return nil
	}
	return &usage.PlanWindow{UsedPercent: *s.UsedPercentage, ResetsAt: time.Unix(*s.ResetsAt, 0)}
}
