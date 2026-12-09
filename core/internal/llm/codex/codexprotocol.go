package codex

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

// Protocol is everything the codex backend asks of the Codex CLI: the
// command lines it runs, their environment, and how it reads what they
// print. Each implementation is for the Codex versions from Since() up to
// the next one's; a Codex older than every one kept is refused.
type Protocol interface {
	Since() llm.Version
	// ExecArgs is a headless run's command line, after the binary.
	ExecArgs(r Run) []string
	// ExecEnv is a run's environment: base (the caller's), minus anything
	// that would bill an API key, plus the token for the app's MCP server
	// (never on the command line).
	ExecEnv(base []string, mcpToken string) []string
	// Efforts are the routine efforts Codex takes as its reasoning effort.
	Efforts() []string
	Builtins() *llm.BuiltinSet
	// AllowBuiltins validates a routine's builtinTools and says which are
	// allowed, in a dry run only those that can't change anything.
	AllowBuiltins(names []string, dryRun bool) (map[string]bool, error)
	// ProjectInstructions is the folder's file of project instructions.
	ProjectInstructions() string
	// OutputSchema is a routine's output schema in the form Codex asks the
	// model for (written to the file ExecArgs gets as SchemaFile).
	OutputSchema(schema map[string]any) map[string]any
	// Structured reads a run's final message as the routine's output,
	// matching its own schema again.
	Structured(schema map[string]any, final string) (any, error)
	Events(stdout []byte) Events
	// StderrError is the error a failed run printed on standard error.
	StderrError(stderr string) string
	// RunError words a failed run's message: a usage limit, a missing
	// sign-in or tools that couldn't be reached say so plainly.
	RunError(msg string) error
	// LoginCommand signs Codex in, in a terminal.
	LoginCommand() string
	// LoginStatusArgs is the command line that says whether Codex is signed
	// in, as runs read the sign-in (no network).
	LoginStatusArgs() []string
	// LoginProblem reads LoginStatusArgs' output: why Codex isn't signed in,
	// "" when it is.
	LoginProblem(output string, exitedZero bool) string
	// MCPAddArgs registers a stdio MCP server in Codex's own config (every
	// folder), MCPRemoveArgs removes it, and MCPListArgs lists them, which
	// MCPServer reads: the one named name (ok false when there's none).
	MCPAddArgs(name string, command []string) []string
	MCPRemoveArgs(name string) []string
	MCPListArgs() []string
	MCPServer(listOutput []byte, name string) (s llm.MCPServer, ok bool, err error)
}

// Run is a headless run as the backend has worked it out; a protocol
// turns it into Codex's flags and config overrides.
type Run struct {
	Instructions string          // the system prompt, with the folder's project instructions
	Builtins     map[string]bool // the built-in tools allowed (AllowBuiltins)
	MCP          llm.MCPEndpoint // its token goes in the environment (ExecEnv)
	ToolTimeout  time.Duration   // the longest one call to the app's tools may take
	SaveSession  bool
	Model        string // "" is Codex's default
	Effort       string // "" is the model's default
	SchemaFile   string // the output schema's file (OutputSchema), if any
}

// Events is what a run printed.
type Events struct {
	SessionID string
	Final     string // the last agent message
	Completed bool   // its turn completed
	// Failed is the turn's error, LastError the last one reported (maybe retried).
	Failed, LastError                       string
	InputTokens, CachedTokens, OutputTokens int
}

// Protocols are the implementations kept, oldest first.
var Protocols = llm.Protocols[Protocol]{CLI: "Codex", Update: "`npm install -g @openai/codex@latest`, or `brew upgrade --cask codex`",
	Impls: []Protocol{codex0_171_0{}}}
