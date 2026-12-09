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
	"sync"
	"time"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/procgroup"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

// CLI runs the model loop with a headless agent CLI (a CLITool, which says
// how to start it isolated and read its result). The prompt is rendered with
// Dotprompt; the allowed tools are served over a loopback MCP server, so the
// gateway still applies; the CLI runs in the routine's folder, or an empty
// temporary one, with the user prompt on stdin.
type CLI struct {
	Tool CLITool
}

// CLITool is one agent CLI.
type CLITool interface {
	Name() string
	// Command builds a run's command: no tools besides r.MCP, nor the user's
	// own settings. Result reads its output (runErr: its exit error).
	Command(ctx context.Context, r CLIRun) (*exec.Cmd, error)
	Result(r CLIRun, stdout, stderr []byte, runErr error) (*Output, error)
}

// SessionPicker is a Runner (or CLITool) whose CLI picks a saved session's
// ID and reports it in Output.SessionID, instead of taking Job.SessionID.
type SessionPicker interface {
	PicksSessionID() bool
}

// PicksSessionID says whether r picks a saved session's ID itself.
func PicksSessionID(r Runner) bool {
	p, ok := r.(SessionPicker)
	return ok && p.PicksSessionID()
}

// CLIRun is what a CLITool gets for one run.
type CLIRun struct {
	System string // system prompt (the routine's, or a neutral default)
	User   string // user prompt, also given on stdin
	// Model is the routine's as written ("" for the CLI's default), which the
	// tool maps or rejects; the rest is as in Job. SaveSession unset, nothing
	// of the session may be saved; in a DryRun only BuiltinTools that can't
	// change anything are given. OutputSchema's result is Output.Structured;
	// TempDir is a private folder for the run, removed after it.
	Model        string
	Effort       string
	MCP          MCPEndpoint
	MaxTurns     int
	Folder       string
	SaveSession  bool
	SessionID    string
	BuiltinTools []string
	DryRun       bool
	OutputSchema map[string]any
	TempDir      string
}

// MCPEndpoint is the loopback MCP server holding the run's allowed tools.
type MCPEndpoint struct {
	Name  string // server name the CLI should use
	URL   string // streamable HTTP endpoint
	Token string // send as "Authorization: Bearer <Token>"
}

// CLIServer is the MCP server name agent CLIs see the routine's tools under.
func CLIServer() string { return product.Command }

// defaultSystemPrompt replaces the CLI's own when the routine sets none.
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
// process group of its own: stopped, the group is asked to end, the CLI is
// killed after cliWaitDelay, and however it ended the group is then killed,
// so nothing it started outlives it.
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

// splitMessages turns a rendered prompt into an agent CLI's system and user
// prompts: the CLIs take one user turn, so other roles aren't supported.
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

// MCPServer is a stdio MCP server as an agent CLI runs it.
type MCPServer struct {
	Command string
	Args    []string
}

// MCPServeCommand is what an agent CLI runs to start the app's MCP server,
// by a path that survives updates: the installer's link in ~/.local/bin,
// else the command on PATH, else this binary.
func MCPServeCommand() ([]string, error) {
	cli := ""
	if home, err := os.UserHomeDir(); err == nil {
		if p := filepath.Join(home, ".local", "bin", product.Command); isFile(p) {
			cli = p
		}
	}
	if cli == "" {
		if p, err := exec.LookPath(product.Command); err == nil {
			cli, _ = filepath.Abs(p)
		}
	}
	if cli == "" {
		p, err := os.Executable()
		if err != nil {
			return nil, err
		}
		cli = p
	}
	return []string{cli, "mcp", "serve"}, nil
}

// MCPConfig is an agent CLI's MCP servers, with the app's registered as
// Name. CLI is the CLI in words, Command its command; Missing says what not
// having the app's server means, Lists what having it does, Note what
// connecting does. Server reads it (ok false when absent); Remove and Add
// take it out and put it in. Cache, for a CLI read by running it, keeps
// Check's answer a minute for the CLI at Path.
type MCPConfig struct {
	Name, CLI, Command   string
	Missing, Lists, Note string
	Server               func(ctx context.Context) (s MCPServer, ok bool, err error)
	Remove               func(ctx context.Context) error
	Add                  func(ctx context.Context, command []string) error
	Cache                *Cache
	Path                 string
}

// Problem says why the CLI doesn't have the app's MCP server, "" when it has.
func (c MCPConfig) Problem(ctx context.Context) (string, error) {
	s, ok, err := c.Server(ctx)
	if err != nil {
		return "", err
	}
	return c.problem(s, ok), nil
}

// Check is Problem kept in Cache, if any, where an unreadable answer is the problem.
func (c MCPConfig) Check(ctx context.Context) (string, error) {
	if c.Cache == nil {
		return c.Problem(ctx)
	}
	problem, err := c.Cache.Get(c.Path, func() (string, error) { return c.Problem(ctx) })
	if err != nil {
		problem = "can't tell whether " + c.CLI + " has " + c.Name + "'s MCP server: " + err.Error()
	}
	return problem, nil
}

func (c MCPConfig) problem(s MCPServer, ok bool) string {
	switch {
	case !ok:
		return c.CLI + " doesn't have " + c.Name + "'s MCP server, so " + c.Missing
	case s.Command != "" && filepath.IsAbs(s.Command) && !isFile(s.Command):
		return c.CLI + "'s " + c.Name + " MCP server runs " + s.Command + ", which isn't there anymore"
	}
	return ""
}

// Connect gives the CLI the app's MCP server, run by command, replacing one
// whose command is gone; already is true when it had it.
func (c MCPConfig) Connect(ctx context.Context, command []string) (already bool, err error) {
	if c.Cache != nil {
		defer c.Cache.Forget()
	}
	s, there, err := c.Server(ctx)
	if err != nil || c.problem(s, there) == "" {
		return err == nil, err
	}
	if there {
		if err := c.Remove(ctx); err != nil {
			return false, err
		}
	}
	if err := c.Add(ctx, command); err != nil {
		return false, err
	}
	if problem, err := c.Problem(ctx); err != nil {
		return false, err
	} else if problem != "" {
		return false, errors.New(c.Command + " mcp add didn't register it: " + problem)
	}
	return false, nil
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// FindCLI is an agent CLI's binary, as look finds it, and its version's
// protocol (at). Not on PATH, the login PATH is saved again (at most once a
// minute) and it's looked for again.
func FindCLI[P any](e Env, look func() (string, error), at func(ctx context.Context, path, cacheFile string) (P, error)) (string, P, error) {
	var none P
	path, err := look()
	if err != nil {
		if info, err := os.Stat(e.LoginPath); e.SaveLoginPath != nil && (err != nil || time.Since(info.ModTime()) > time.Minute) {
			_ = e.SaveLoginPath(e.LoginPath)
		}
		if path, err = look(); err != nil {
			return "", none, err
		}
	}
	protocol, err := at(context.Background(), path, e.CLIVersions)
	if err != nil {
		return "", none, err
	}
	return path, protocol, nil
}

// CLIProblem says what's wrong with an agent CLI from FindCLI's error: too
// old, missing (notFound, said as notInstalled), or can't be used.
func CLIProblem(name string, err, notFound error, notInstalled string) string {
	var old *TooOldError
	switch {
	case errors.As(err, &old):
		return err.Error()
	case errors.Is(err, notFound):
		return notInstalled
	}
	return name + " can't be used: " + err.Error()
}

// Cache keeps an answer about the agent CLI at a path for a minute.
type Cache struct {
	mu     sync.Mutex
	path   string
	at     time.Time
	answer string
}

// Get is the answer for path, asked again after a minute; errors aren't kept.
func (c *Cache) Get(path string, ask func() (string, error)) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.path == path && time.Since(c.at) < time.Minute {
		return c.answer, nil
	}
	answer, err := ask()
	if err != nil {
		return "", err
	}
	c.path, c.at, c.answer = path, time.Now(), answer
	return answer, nil
}

// Forget drops the answer kept.
func (c *Cache) Forget() {
	c.mu.Lock()
	c.path, c.at = "", time.Time{}
	c.mu.Unlock()
}
