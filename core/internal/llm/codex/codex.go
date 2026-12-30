package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type Codex struct {
	Path     string
	Protocol Protocol
}

func (b *Codex) protocol() Protocol {
	if b.Protocol == nil {
		return Protocols.Newest()
	}
	return b.Protocol
}

func (*Codex) Name() string { return "codex" }

func (*Codex) PicksSessionID() bool { return true }

var ErrNoCodex error = &llm.NotInstalledError{Text: "codex backend: the `codex` CLI isn't on PATH (https://developers.openai.com/codex/cli)"}

func FindCodex() (string, error) {
	p, err := exec.LookPath("codex")
	if err != nil {
		return "", ErrNoCodex
	}
	return p, nil
}

func CheckCodexBuiltins(names []string) error {
	_, err := Protocols.Newest().AllowBuiltins(names, false)
	return err
}

func Model(name string) (string, error) {
	if id, ok := llm.ModelID(name, llm.OpenAIProvider); ok {
		return id, nil
	}
	return "", fmt.Errorf("only OpenAI models run on Codex, not %q", name)
}

func codexEffort(p Protocol, e string) (string, error) {
	if e == "" || slices.Contains(p.Efforts(), e) {
		return e, nil
	}
	return "", fmt.Errorf("effort %q isn't one Codex takes (%s)", e, strings.Join(p.Efforts(), ", "))
}

func (b *Codex) Command(ctx context.Context, r llm.CLIRun) (*exec.Cmd, error) {
	p := b.protocol()
	model, err := Model(r.Model)
	if err != nil {
		return nil, err
	}
	effort, err := codexEffort(p, r.Effort)
	if err != nil {
		return nil, err
	}
	builtins, err := p.AllowBuiltins(r.BuiltinTools, r.DryRun)
	if err != nil {
		return nil, err
	}
	instructions, err := llm.WithProjectInstructions(r.System, r.Folder, p.ProjectInstructions())
	if err != nil {
		return nil, err
	}
	run := Run{
		Instructions: instructions, Builtins: builtins, MCP: r.MCP, ToolTimeout: llm.ToolCallTimeout,
		SaveSession: r.SaveSession, Model: model, Effort: effort,
	}
	if r.OutputSchema != nil {
		if run.SchemaFile, err = writeCodexSchema(r.TempDir, p.OutputSchema(r.OutputSchema)); err != nil {
			return nil, err
		}
	}
	cmd := exec.CommandContext(ctx, b.Path, p.ExecArgs(run)...)
	cmd.Env = p.ExecEnv(os.Environ(), r.MCP.Token)
	return cmd, nil
}

func writeCodexSchema(dir string, schema map[string]any) (string, error) {
	if dir == "" {
		return "", errors.New("codex: no folder for the output schema")
	}
	b, err := json.Marshal(schema)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "output-schema.json")
	return path, os.WriteFile(path, b, 0o600)
}

func (b *Codex) Result(r llm.CLIRun, stdout, stderr []byte, runErr error) (*llm.Output, error) {
	p := b.protocol()
	ev := p.Events(stdout)
	model, _ := Model(r.Model)
	out := &llm.Output{Text: ev.Final, Model: model, SessionID: ev.SessionID,
		InputTokens: ev.InputTokens, CachedTokens: ev.CachedTokens, OutputTokens: ev.OutputTokens}
	if !r.SaveSession {
		out.SessionID = ""
	}
	if runErr == nil && ev.Failed == "" && ev.Completed && strings.TrimSpace(ev.Final) != "" {
		if r.OutputSchema != nil {
			v, err := p.Structured(r.OutputSchema, ev.Final)
			if err != nil {
				return out, fmt.Errorf("%w: %w", errors.New("codex: the result isn't the JSON the prompt's output schema asks for"), err)
			}
			out.Structured = v
		}
		return out, nil
	}
	msg := ev.Failed
	if msg == "" {
		msg = ev.LastError
	}
	if msg == "" {
		msg = p.StderrError(string(stderr))
	}
	switch {
	case msg == "" && runErr != nil:
		msg = runErr.Error()
	case msg == "" && ev.Completed:
		msg = "the run ended without a final message"
	case msg == "":
		msg = "the run ended before its turn completed"
	}
	return out, p.RunError(msg)
}

var CodexLoginStatus = func(ctx context.Context, path string, p Protocol) (problem string, err error) {
	out, err := exec.CommandContext(ctx, path, p.LoginStatusArgs()...).CombinedOutput()
	var exit *exec.ExitError
	if err == nil || errors.As(err, &exit) {
		return p.LoginProblem(string(out), err == nil), nil
	}
	return "", err
}

var RunCodex = func(ctx context.Context, path string, args ...string) ([]byte, error) {
	return llm.RunCLI(ctx, "codex", path, args...)
}

const Name = "codex"

type backend struct {
	llm.Unsupported
	env llm.Env
}

func New(e llm.Env) llm.Backend { return &backend{env: e} }

func (b *backend) find() (*llm.InstalledCLI, Protocol, error) {
	return llm.FindCLI(&b.env, FindCodex, Protocols)
}

func (b *backend) CLI() *llm.InstalledCLI {
	_, _, _ = b.find()
	return b.env.KnownCLI
}

func (*backend) Name() string { return Name }

func (b *backend) New() (llm.Runner, error) {
	is, protocol, err := b.find()
	if err != nil {
		return nil, err
	}
	return &llm.CLI{Tool: &Codex{Path: is.Path, Protocol: protocol}}, nil
}

func (*backend) Info() llm.Info {
	return llm.Info{Title: "Codex", RunsOn: "Codex's own sign-in", About: "OpenAI's Codex CLI, on its own sign-in.", Description: "OpenAI's Codex CLI",
		NoLimit:      "The app can't read Codex's usage, so it sets no limit. A run that hits Codex's own fails, and says so.",
		Experimental: true, DefaultModel: "Codex's default", Builtins: Protocols.Newest().Builtins()}
}
func (*backend) Able() llm.Able { return able{} }

type able struct{ llm.AbleToRunAll }

func (able) RunsOn(model string) (string, error) {
	if model != "" && !strings.ContainsAny(model, "-./0123456789") {
		return "", fmt.Errorf("the family %q can't run on Codex, only a model's exact name: it has no way to ask which is the newest", model)
	}
	return Model(model)
}

func (able) Efforts() []string { return Protocols.Newest().Efforts() }

func (able) CheckBuiltins(names []string, fixed llm.Fixed) error {
	return cmp.Or(CheckCodexBuiltins(names), Protocols.Newest().Builtins().CheckFixed(names, fixed))
}

func (b *backend) Ready() (said.Text, string) {
	if _, _, err := b.find(); err != nil {
		return llm.CLIProblem("Codex", err, ErrNoCodex, "codex", "https://developers.openai.com/codex/cli", Protocols.Newest().LoginCommand()), ""
	}
	return said.Text{}, ""
}

func (b *backend) SignedOut(ctx context.Context) said.Text {
	is, protocol, err := b.find()
	if err != nil {
		return said.Text{}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if problem, err := CodexLoginStatus(ctx, is.Path, protocol); err == nil && problem != "" {
		return said.T("Codex isn't signed in (" + problem + ")")
	}
	return said.Text{}
}

func (b *backend) SignsIn(ctx context.Context, says io.Writer) error {
	is, protocol, err := b.find()
	if err != nil {
		return err
	}
	return llm.SignsInWith(ctx, says, is.Path, os.Environ(), protocol.LoginArgs()...)
}

func (*backend) Keys() []llm.Key {
	return []llm.Key{{Name: Name, Elsewhere: "nothing of Codex's own sign-in is stored here: `codex logout` ends it"}}
}

func (b *backend) MCP() (llm.MCPConfig, bool) {
	is, protocol, err := b.find()
	if err != nil {
		return llm.MCPConfig{}, false
	}
	return mcpConfig(is.Path, protocol), true
}

func mcpConfig(path string, p Protocol) llm.MCPConfig {
	name := product.Command
	run := func(ctx context.Context, args []string) error {
		_, err := RunCodex(ctx, path, args...)
		return err
	}
	return llm.MCPConfig{
		Name: name, CLI: "Codex", Command: "codex", Missing: "its sessions don't list its tools",
		Lists: "its sessions list its tools in every folder", Note: "a new session lists its tools",
		Server: func(context.Context) (llm.MCPServer, bool, error) {
			file, err := configFile()
			if err != nil {
				return llm.MCPServer{}, false, err
			}
			b, err := os.ReadFile(file)
			if errors.Is(err, fs.ErrNotExist) {
				return llm.MCPServer{}, false, nil
			}
			if err != nil {
				return llm.MCPServer{}, false, err
			}
			s, ok := p.MCPServer(b, name)
			return s, ok, nil
		},
		Remove: func(ctx context.Context) error { return run(ctx, p.MCPRemoveArgs(name)) },
		Add:    func(_ context.Context, r llm.MCPRegistration) error { return appendToConfig(p.MCPTable(name, r)) },
	}
}

func configFile() (string, error) {
	dir := os.Getenv("CODEX_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".codex")
	}
	return filepath.Join(dir, "config.toml"), nil
}

func appendToConfig(table string) error {
	file, err := configFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(table)
	return cmp.Or(err, f.Close())
}
