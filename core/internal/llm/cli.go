package llm

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/procgroup"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

// CLI runs the model loop with a headless coding-agent CLI on the user's
// own subscription (Claude Code, Codex; another such CLI by adding a
// CLITool). What every such CLI shares lives here:
//
//   - the prompt is rendered with Genkit/Dotprompt, so routine files mean the
//     same thing on every backend;
//   - the allowed tools are served to the CLI from this process over a loopback
//     MCP server, so the gateway (allowlist, call log, dry-run) still applies;
//   - the CLI runs in the routine's folder, or an empty temporary one, and gets
//     the user prompt on stdin;
//   - a saved session's ID is recorded whichever side picks it: the caller
//     (a CLI that saves under an ID it's given) or the CLI (a SessionPicker,
//     which reports it in Output.SessionID).
//
// A CLITool only says how to start its CLI headless and isolated from the
// user's own setup, and how to read its result.
type CLI struct {
	Tool CLITool
}

// CLITool is one agent CLI.
type CLITool interface {
	// Name is the backend name (the llm.backend setting value).
	Name() string
	// Command builds the command for one run. It must not give the CLI any tools
	// besides the MCP server in r.MCP, nor load the user's own settings.
	Command(ctx context.Context, r CLIRun) (*exec.Cmd, error)
	// Result reads the finished command's output into a result. r is the run
	// it was started for; runErr is the command's exit error, if any.
	Result(r CLIRun, stdout, stderr []byte, runErr error) (*Output, error)
}

// SessionPicker is a Runner (or a CLITool) whose CLI picks the ID of a session
// it saves, and reports it in Output.SessionID, instead of saving it under an
// ID it's given (Job.SessionID).
type SessionPicker interface {
	PicksSessionID() bool
}

// PicksSessionID says whether r picks a saved session's ID itself (otherwise
// the caller gives it one in Job.SessionID).
func PicksSessionID(r Runner) bool {
	p, ok := r.(SessionPicker)
	return ok && p.PicksSessionID()
}

// CLIRun is what a CLITool gets for one run.
type CLIRun struct {
	System string // system prompt (the routine's, or a neutral default)
	User   string // user prompt, also given on stdin
	// Model is the routine's model as written in its frontmatter
	// (e.g. "anthropic/claude-sonnet-5-5"); empty means the CLI's default. The
	// tool maps it to its own naming, or rejects models it can't run.
	Model string
	// Effort is the routine's effort (low … max), "" for the CLI's default.
	Effort   string
	MCP      MCPEndpoint
	MaxTurns int
	// Folder is the run's working directory when the routine sets one ("" for
	// an empty temporary folder); a tool may read its project instructions.
	Folder string
	// SaveSession keeps the session; otherwise nothing of it may be saved.
	// SessionID is the ID to keep it under, for a tool that takes one (empty
	// for a SessionPicker, which reports the ID its CLI picked).
	SaveSession bool
	SessionID   string
	// BuiltinTools are the CLI's own tools to allow, explicitly. In a dry run
	// (DryRun) the tool must give only those that can't change anything.
	BuiltinTools []string
	DryRun       bool
	// OutputSchema is the routine's output schema, if any: the tool asks the
	// CLI for a result in that shape and returns it as Output.Structured.
	OutputSchema map[string]any
	// TempDir is a private folder for this run only, removed after it (e.g.
	// for files the CLI reads its options from). It isn't the working folder.
	TempDir string
}

// MCPEndpoint is the loopback MCP server holding the run's allowed tools.
type MCPEndpoint struct {
	Name  string // server name the CLI should use
	URL   string // streamable HTTP endpoint
	Token string // send as "Authorization: Bearer <Token>"
}

// CLIServer is the MCP server name agent CLIs see the routine's tools under:
// the app's command name.
func CLIServer() string { return product.Command }

// defaultSystemPrompt replaces the CLI's own (coding-agent) system prompt when
// the routine doesn't set one.
const defaultSystemPrompt = "You carry out an automation routine for the user, unattended: " +
	"nobody will answer questions, so finish the task with the tools provided, then reply as the routine asks."

// cliWaitDelay is how long a killed agent CLI's output is waited for.
var cliWaitDelay = 5 * time.Second

// Name implements Runner.
func (b *CLI) Name() string { return b.Tool.Name() }

// PicksSessionID implements SessionPicker: its tool's CLI picks the ID.
func (b *CLI) PicksSessionID() bool {
	p, ok := b.Tool.(SessionPicker)
	return ok && p.PicksSessionID()
}

// Run implements Runner.
func (b *CLI) Run(ctx context.Context, j Job) (*Output, error) {
	g := NewGenkit(ctx, j)
	p, err := genkit.LoadPromptFromSource(g, j.Source, j.Name, "")
	if err != nil {
		return nil, fmt.Errorf("prompt %s: %w", j.Name, err)
	}
	rendered, err := p.Render(ctx, j.Input)
	if err != nil {
		return nil, fmt.Errorf("prompt %s: render: %w", j.Name, err)
	}
	system, user, err := splitMessages(rendered.Messages)
	if err != nil {
		return nil, fmt.Errorf("prompt %s: %w", j.Name, err)
	}
	if system == "" {
		system = defaultSystemPrompt
	}
	if j.Instructions != "" {
		system += "\n\n" + j.Instructions
	}

	url, token, stop, err := serveTools(j.Tools)
	if err != nil {
		return nil, err
	}
	defer stop()

	tmp, err := os.MkdirTemp("", product.Command+"-cli-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	run := CLIRun{
		System: system, User: user, Model: rendered.Model, Effort: j.Effort, MaxTurns: j.MaxTurns,
		MCP:    MCPEndpoint{Name: CLIServer(), URL: url, Token: token},
		Folder: j.Folder, SaveSession: j.SaveSession, SessionID: j.SessionID, BuiltinTools: j.BuiltinTools, DryRun: j.DryRun,
		OutputSchema: OutputSchema(rendered), TempDir: tmp,
	}
	cmd, err := b.Tool.Command(ctx, run)
	if err != nil {
		return nil, err
	}
	if j.Folder != "" {
		if info, err := os.Stat(j.Folder); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("folder %s doesn't exist (routines.%s.folder)", j.Folder, j.Name)
		}
		cmd.Dir = j.Folder
	} else {
		dir, err := os.MkdirTemp("", product.Command+"-run-")
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		cmd.Dir = dir // empty: no project instructions or settings to pick up
	}
	cmd.Stdin = strings.NewReader(user)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := RunInGroup(cmd, cmd.Run)
	out, err := b.Tool.Result(run, stdout.Bytes(), stderr.Bytes(), runErr)
	if out != nil {
		out.Schema = OutputSchema(rendered)
		switch {
		case !j.SaveSession:
			out.SessionID = "" // nothing was kept
		case out.SessionID == "":
			out.SessionID = j.SessionID
		}
	}
	return out, err
}

// RunInGroup runs an agent CLI's cmd (with run: cmd.Run, cmd.Output, …) in a
// process group of its own, so that it ends with everything it started (a
// tool's command, a background process). Stopped (the run cancelled, the
// scheduler stopping), the group is asked to end, then the CLI is killed after
// cliWaitDelay; what it started that still holds its output (a process that
// left the group) mustn't keep the run from ending. However it ended, the
// group is then killed: nothing the CLI left behind outlives it.
func RunInGroup(cmd *exec.Cmd, run func() error) error {
	procgroup.New(cmd)
	if cmd.Cancel != nil { // made with exec.CommandContext
		cmd.Cancel = func() error {
			procgroup.Signal(cmd, false)
			return nil
		}
	}
	cmd.WaitDelay = cliWaitDelay
	defer procgroup.Signal(cmd, true)
	return run()
}

// OutputSchema is the rendered prompt's output schema (Dotprompt output:), or nil.
func OutputSchema(opts *ai.GenerateActionOptions) map[string]any {
	if opts == nil || opts.Output == nil || len(opts.Output.JsonSchema) == 0 {
		return nil
	}
	return opts.Output.JsonSchema
}

// ToolCallTimeout is how long an agent CLI lets one call to the app's tools
// run: an hour, so the routine's own timeout is what ends a run.
const ToolCallTimeout = time.Hour

// WithProjectInstructions adds the folder's project instructions file (the
// CLI's own: CLAUDE.md, AGENTS.md), if any, to the system prompt.
func WithProjectInstructions(system, folder, file string) (string, error) {
	if folder == "" {
		return system, nil
	}
	path := filepath.Join(folder, file)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return system, nil
	}
	if err != nil {
		return "", err
	}
	return system + "\n\n# Project instructions (" + path + ")\n\n" + strings.TrimSpace(string(b)), nil
}

// startMessage is the user turn for prompts written entirely as system text.
const startMessage = "Run the routine now."

// splitMessages turns a rendered prompt into an agent CLI's system prompt (or
// instructions) and the user prompt. The CLIs take one user turn, so other
// roles aren't supported. A system-only prompt gets a short user turn that starts it.
func splitMessages(msgs []*ai.Message) (system, user string, err error) {
	var sys, usr []string
	for _, m := range msgs {
		switch m.Role {
		case ai.RoleSystem:
			sys = append(sys, m.Text())
		case ai.RoleUser:
			usr = append(usr, m.Text())
		default:
			return "", "", fmt.Errorf("agent CLI backends support only system and user messages, not %q", m.Role)
		}
	}
	if len(usr) == 0 {
		if len(sys) == 0 {
			return "", "", errors.New("prompt renders nothing")
		}
		usr = []string{startMessage}
	}
	return strings.Join(sys, "\n\n"), strings.Join(usr, "\n\n"), nil
}

// serveTools exposes the gateway tools as an MCP server on a loopback port,
// guarded by a random bearer token. stop shuts it down.
func serveTools(tools []Tool) (url, token string, stop func(), err error) {
	srv := sdk.NewServer(&sdk.Implementation{Name: product.Command, Version: "routine"}, nil)
	for _, t := range tools {
		call := t.Call
		srv.AddTool(&sdk.Tool{
			Name: t.Name, Description: t.Description, InputSchema: t.InputSchema, Annotations: t.Annotations,
		}, func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			args := map[string]any{}
			if len(req.Params.Arguments) > 0 {
				if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
					return textResult("invalid arguments: "+err.Error(), true), nil
				}
			}
			out, err := call(ctx, args)
			if err != nil {
				return textResult(err.Error(), true), nil
			}
			return out, nil
		})
	}

	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", nil, err
	}
	token = hex.EncodeToString(b)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", nil, err
	}
	mcpHandler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil)
	hs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mcpHandler.ServeHTTP(w, r)
	})}
	go func() { _ = hs.Serve(ln) }()
	return "http://" + ln.Addr().String() + "/mcp", token, func() { _ = hs.Close() }, nil
}
