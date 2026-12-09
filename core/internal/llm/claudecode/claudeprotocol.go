package claudecode

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

// Protocol is everything the claude-code backend asks of Claude Code: the
// command lines it runs and how it reads what they print. Each
// implementation is for the Claude Code versions from Since() up to the
// next one's, so updating the app never makes me update Claude Code, until
// it's older than every one kept.
type Protocol interface {
	Since() llm.Version
	// RunArgs is a headless run's command line, after the binary.
	RunArgs(r ClaudeRun) []string
	// RunEnv is a run's environment: base (the caller's), minus anything
	// that would bill an API key, plus the OAuth token when there's one.
	RunEnv(base []string, oauthToken string) []string
	// Result reads a run's standard output.
	Result(stdout []byte) (ClaudeResult, error)
	// UsageArgs is the command line that prints the plan's usage report.
	UsageArgs() []string
	// UsageReport reads the plan's limits from UsageArgs' output.
	UsageReport(stdout []byte) ([]usage.Limit, error)
	// MCPAddArgs registers a stdio MCP server at user scope, MCPRemoveArgs
	// removes it.
	MCPAddArgs(name string, command []string) []string
	MCPRemoveArgs(name string) []string
	// MCPServer is the user-scope MCP server registered as name, read from
	// Claude Code's own config (no claude process, so it's quick enough for
	// every scheduler pass); ok is false when there's none.
	MCPServer(name string) (s llm.MCPServer, ok bool, err error)
	// ProjectInstructions is the folder's file of project instructions.
	ProjectInstructions() string
	Builtins() *llm.BuiltinSet
	// PlanLimit reads a run's message as the plan's usage limit being hit,
	// nil for any other message.
	PlanLimit(msg string, now time.Time) *llm.PlanLimitError
	// SignInHint is what to add to a run's error message when it's Claude
	// Code not signed in (how to sign in), "" for any other.
	SignInHint(msg string) string
	StatusLine() (statusline.Format, error)
	// StatusLineUsage reads the plan's 5-hour (session) and weekly windows
	// from the status line's input; nil for one it doesn't carry.
	StatusLineUsage(input []byte) (session, weekly *usage.PlanWindow, err error)
}

// ClaudeStatusLineFormats are the status line formats of every implementation
// kept, newest first, each once: where to look for the app's status line
// when the installed Claude Code can't say (it's gone, or too old).
func ClaudeStatusLineFormats() []statusline.Format {
	var out []statusline.Format
	for i := len(Protocols.Impls) - 1; i >= 0; i-- {
		f, err := Protocols.Impls[i].StatusLine()
		if err == nil && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// ForStatusLine is the implementation for the Claude Code that ran
// the status line, from the version its input carries (no claude process:
// the status line runs often); the newest when it carries none.
func ForStatusLine(input []byte) (Protocol, error) {
	var in struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(input, &in) != nil || in.Version == "" {
		return Protocols.Newest(), nil
	}
	v, err := llm.ParseVersion(in.Version)
	if err != nil {
		return Protocols.Newest(), nil
	}
	return Protocols.For(v)
}

// ClaudeRun is a headless run as the backend has worked it out; a protocol
// turns it into Claude Code's flags (the user prompt comes on stdin).
type ClaudeRun struct {
	System      string
	Builtins    []string // the built-in tools allowed; none is no built-ins
	MCP         llm.MCPEndpoint
	ToolTimeout time.Duration // the longest one call to the app's tools may take
	MaxTurns    int
	Schema      string // the output's JSON schema, if any
	SessionID   string // the session to save under; "" saves none
	Model       string // "" is Claude Code's default
	Effort      string
}

// ClaudeResult is what a run printed.
type ClaudeResult struct {
	Text       string
	Structured any
	IsError    bool
	Subtype    string
	// Tokens: input counts cached and cache-creating input too.
	InputTokens, OutputTokens, CachedTokens int
}

// Protocols are the implementations kept, oldest first.
var Protocols = llm.Protocols[Protocol]{CLI: "Claude Code", Update: "`claude update`", Impls: []Protocol{claudeCode2_1_331{}}}
