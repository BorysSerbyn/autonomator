package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/procgroup"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type CLI struct {
	Tool CLITool
}

type CLITool interface {
	Name() string
	Command(ctx context.Context, r CLIRun) (*exec.Cmd, error)
	Result(r CLIRun, stdout, stderr []byte, runErr error) (*Output, error)
}

type SessionPicker interface {
	PicksSessionID() bool
}

func PicksSessionID(r Runner) bool {
	p, ok := r.(SessionPicker)
	return ok && p.PicksSessionID()
}

type CLIRun struct {
	System       string
	User         string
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

type MCPEndpoint struct {
	Name  string
	URL   string
	Token string
}

func CLIServer() string { return product.Command }

const defaultSystemPrompt = "You carry out an automated task for the user, unattended: " +
	"nobody will answer questions, so finish the task with the tools provided, then reply as the task asks."

var cliWaitDelay = 5 * time.Second

func (b *CLI) Name() string { return b.Tool.Name() }

func (b *CLI) PicksSessionID() bool {
	p, ok := b.Tool.(SessionPicker)
	return ok && p.PicksSessionID()
}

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
			return nil, fmt.Errorf("folder %s doesn't exist", j.Folder)
		}
		cmd.Dir = j.Folder
	} else {
		dir, err := os.MkdirTemp("", product.Command+"-run-")
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		cmd.Dir = dir
	}
	cmd.Stdin = strings.NewReader(user)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := RunInGroup(cmd)
	out, err := b.Tool.Result(run, stdout.Bytes(), stderr.Bytes(), runErr)
	if out != nil {
		out.Schema = OutputSchema(rendered)
		switch {
		case !j.SaveSession:
			out.SessionID = ""
		case out.SessionID == "":
			out.SessionID = j.SessionID
		}
	}
	return out, err
}

func RunInGroup(cmd *exec.Cmd) error {
	if cmd.Cancel != nil {
		cmd.Cancel = func() error {
			procgroup.Signal(cmd, false)
			return nil
		}
	}
	cmd.WaitDelay = cliWaitDelay
	if err := procgroup.Start(cmd); err != nil {
		return err
	}
	defer procgroup.Signal(cmd, true)
	return cmd.Wait()
}

func OutputSchema(opts *ai.GenerateActionOptions) map[string]any {
	if opts == nil || opts.Output == nil || len(opts.Output.JsonSchema) == 0 {
		return nil
	}
	return opts.Output.JsonSchema
}

const ToolCallTimeout = time.Hour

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

const startMessage = "Run the task now."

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

func serveTools(tools []Tool) (url, token string, stop func(), err error) {
	srv := sdk.NewServer(&sdk.Implementation{Name: product.Command, Version: "run"}, nil)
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
	l, err := mcp.Listen("", map[string]*sdk.Server{"": srv})
	if err != nil {
		return "", "", nil, err
	}
	return l.URL, l.Token, func() { l.Close(0) }, nil
}

type MCPServer struct {
	URL    string
	Helper string
}

type MCPRegistration struct {
	URL    string
	Helper string
}

func AppMCPServer(url, configPath string) (MCPRegistration, error) {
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
			return MCPRegistration{}, err
		}
		cli = p
	}
	return MCPRegistration{URL: url, Helper: shellCommand(cli, "--config", configPath, "mcp", "token", url)}, nil
}

type MCPConfig struct {
	Name, CLI, Command   string
	Missing, Lists, Note string
	Server               func(ctx context.Context) (s MCPServer, ok bool, err error)
	Remove               func(ctx context.Context) error
	Add                  func(ctx context.Context, r MCPRegistration) error
	Cache                *Cache
	Path                 string
}

func (c MCPConfig) Problem(ctx context.Context, want MCPRegistration) (string, error) {
	s, ok, err := c.Server(ctx)
	if err != nil {
		return "", err
	}
	return c.problem(s, ok, want), nil
}

func (c MCPConfig) Check(ctx context.Context, want MCPRegistration) (string, error) {
	if c.Cache == nil {
		return c.Problem(ctx, want)
	}
	problem, err := c.Cache.Get(c.Path+"\n"+want.URL+"\n"+want.Helper, func() (string, error) { return c.Problem(ctx, want) })
	if err != nil {
		problem = "can't tell whether " + c.CLI + " has " + c.Name + "'s MCP server: " + err.Error()
	}
	return problem, nil
}

func (c MCPConfig) problem(s MCPServer, ok bool, want MCPRegistration) string {
	switch {
	case !ok:
		return c.CLI + " doesn't have " + c.Name + "'s MCP server, so " + c.Missing
	case s.URL != want.URL:
		return c.CLI + "'s " + c.Name + " MCP server isn't the one the daemon serves, at " + want.URL
	case s.Helper != want.Helper:
		return c.CLI + " doesn't get the token for " + c.Name + "'s MCP server by running `" + want.Helper + "`"
	}
	return ""
}

func (c MCPConfig) Connect(ctx context.Context, want MCPRegistration) (already bool, err error) {
	if c.Cache != nil {
		defer c.Cache.Forget()
	}
	s, there, err := c.Server(ctx)
	if err != nil || c.problem(s, there, want) == "" {
		return err == nil, err
	}
	if there {
		if err := c.Remove(ctx); err != nil {
			return false, err
		}
	}
	if err := c.Add(ctx, want); err != nil {
		return false, err
	}
	if problem, err := c.Problem(ctx, want); err != nil {
		return false, err
	} else if problem != "" {
		return false, errors.New(c.Command + " didn't register it: " + problem)
	}
	return false, nil
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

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

type NotInstalledError struct{ Text string }

func (e *NotInstalledError) Error() string { return e.Text }

func CLIProblem(name string, err, notFound error, install ...string) said.Text {
	var old *TooOldError
	switch {
	case errors.As(err, &old):
		return said.T(err.Error())
	case errors.Is(err, notFound):
		text := fmt.Sprintf("%s isn't installed (no %s command found): install it from %s and sign in to it", name, install[0], install[1])
		if len(install) > 2 {
			text += " with `" + install[2] + "`"
		}
		return said.T(text)
	}
	return said.F("%s can't be used: %s", name, err)
}

func SignsInWith(ctx context.Context, says io.Writer, forget *Cache, path string, env []string, args ...string) error {
	defer forget.Forget()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env, cmd.Stdout, cmd.Stderr = env, says, says
	return RunInGroup(cmd)
}

type Cache struct {
	mu     sync.Mutex
	path   string
	at     time.Time
	answer string
}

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

func (c *Cache) Forget() {
	c.mu.Lock()
	c.path, c.at = "", time.Time{}
	c.mu.Unlock()
}
