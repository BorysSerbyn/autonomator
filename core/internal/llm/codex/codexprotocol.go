package codex

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

type Protocol interface {
	Since() llm.Version
	ExecArgs(r Run) []string
	ExecEnv(base []string, mcpToken string) []string
	Efforts() []string
	Builtins() *llm.BuiltinSet
	AllowBuiltins(names []string, dryRun bool) (map[string]bool, error)
	ProjectInstructions() string
	OutputSchema(schema map[string]any) map[string]any
	Structured(schema map[string]any, final string) (any, error)
	Events(stdout []byte) Events
	StderrError(stderr string) string
	RunError(msg string) error
	LoginCommand() string
	LoginStatusArgs() []string
	LoginProblem(output string, exitedZero bool) string
	MCPTable(name string, r llm.MCPRegistration) string
	MCPRemoveArgs(name string) []string
	MCPListArgs() []string
	MCPServer(listOutput []byte, name string) (s llm.MCPServer, ok bool, err error)
}

type Run struct {
	Instructions string
	Builtins     map[string]bool
	MCP          llm.MCPEndpoint
	ToolTimeout  time.Duration
	SaveSession  bool
	Model        string
	Effort       string
	SchemaFile   string
}

type Events struct {
	SessionID                               string
	Final                                   string
	Completed                               bool
	Failed, LastError                       string
	InputTokens, CachedTokens, OutputTokens int
}

var Protocols = llm.Protocols[Protocol]{CLI: "Codex", Update: "`npm install -g @openai/codex@latest`, or `brew upgrade --cask codex`",
	Impls: []Protocol{codex0_171_0{}}}
