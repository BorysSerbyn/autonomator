package claudecode

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type Protocol interface {
	Since() llm.Version
	RunArgs(r ClaudeRun) []string
	RunEnv(base []string, oauthToken string) []string
	Result(stdout []byte) (ClaudeResult, error)
	UsageArgs() []string
	UsageReport(stdout []byte) ([]usage.Limit, error)
	MCPAddArgs(name string, r llm.MCPRegistration) []string
	MCPRemoveArgs(name string) []string
	MCPServer(name string) (s llm.MCPServer, ok bool, err error)
	ProjectInstructions() string
	Builtins() *llm.BuiltinSet
	PlanLimit(msg string, now time.Time) *llm.PlanLimitError
	SignInHint(msg string) string
	SignInArgs() []string
	SignedInArgs() []string
	SignedIn(stdout []byte) (bool, error)
	StatusLine() (statusline.Format, error)
	StatusLineUsage(input []byte) (session, weekly *usage.PlanWindow, err error)
}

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

type ClaudeRun struct {
	System      string
	Builtins    []string
	MCP         llm.MCPEndpoint
	ToolTimeout time.Duration
	MaxTurns    int
	Schema      string
	SessionID   string
	Model       string
	Effort      string
}

type ClaudeResult struct {
	Text                                    string
	Structured                              any
	IsError                                 bool
	Subtype                                 string
	InputTokens, OutputTokens, CachedTokens int
}

var Protocols = llm.Protocols[Protocol]{CLI: "Claude Code", Update: "`claude update`", Impls: []Protocol{claudeCode2_1_331{}}}
