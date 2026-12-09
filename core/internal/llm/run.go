package llm

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/firebase/genkit/go/genkit"
	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

const MaxTurns = 30

type Agent struct {
	Connect Connect
	Backend Runner
	DryRun  bool
	Log     io.Writer
}

type Connect func(ctx context.Context, server string) (*mcp.Session, error)

type Request struct {
	Name         string
	Source       string
	Origin       string
	Input        map[string]any
	Tools        []string
	Servers      []string
	Partials     map[string]string
	Effort       string
	Folder       string
	SaveSession  bool
	SessionID    string
	BuiltinTools []string
	Contract     Contract
}

type Write struct {
	Tool   string         `json:"tool" desc:"Tool is the routine's name for it (server/tool when it names the server)."`
	Server string         `json:"server,omitempty" desc:"Server is the server offering it (absent in records from before\nthey said)."`
	Args   map[string]any `json:"args"`
	Error  string         `json:"error,omitempty" desc:"Error is the tool's error, when the call failed."`
}

type Result struct {
	Text         string  `json:"text"`
	Writes       []Write `json:"writes"`
	Calls        []Call  `json:"calls,omitempty" desc:"Calls are every tool call, in order (absent in records from before\nthey were kept)."`
	DryRun       bool    `json:"dryRun"`
	Backend      string  `json:"backend"`
	SessionID    string  `json:"-"`
	ToolCalls    int     `json:"toolCalls"`
	InputTokens  int     `json:"inputTokens"`
	OutputTokens int     `json:"outputTokens"`
	CachedTokens int     `json:"cachedTokens"`
	CostUSD      float64 `json:"costUsd,omitempty" desc:"CostUSD is the run's cost at API list prices: api runs on Anthropic's API only (agent CLI\nruns are on the CLI's own plan, and the app never works out a cost for them)."`
	PromptSource string  `json:"promptSource" desc:"the routine file"`
	Output       any     `json:"output,omitempty" desc:"Output is the result in the shape the routine declared (Dotprompt\noutput: schema), validated; absent for routines without one."`
	Outcome      string  `json:"outcome,omitempty" desc:"Outcome is the routine's own report when the run succeeded: done or\nnothing_to_do (a failed report fails the run). Reason says why."`
	Reason       string  `json:"reason,omitempty"`
	Case         string  `json:"case,omitempty" desc:"Case is the nothing-to-do case a nothing_to_do report cited (one of\nthe routine's autonomator.outcome.nothingToDo); Evidence is what the\nreport gave as showing its outcome."`
	Evidence     string  `json:"evidence,omitempty"`

	reported *reported
	reauth   error
	writeOf  []int
	kept     int

	mu sync.Mutex
}

func (r *Result) report(rep *reported) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reported = rep
}

type Runner interface {
	Name() string
	Run(ctx context.Context, j Job) (*Output, error)
}

type Job struct {
	Name         string
	Source       string
	Input        map[string]any
	Partials     map[string]string
	Tools        []Tool
	MaxTurns     int
	Instructions string
	Effort       string
	Folder       string
	SaveSession  bool
	SessionID    string
	BuiltinTools []string
	DryRun       bool
}

type Output struct {
	Text                                    string
	InputTokens, OutputTokens, CachedTokens int
	CostUSD                                 float64
	Model                                   string
	Priced                                  bool
	Schema                                  map[string]any
	Structured                              any
	SessionID                               string
}

type Tool struct {
	Name        string
	Description string
	InputSchema map[string]any
	Annotations *sdk.ToolAnnotations
	Call        func(ctx context.Context, args map[string]any) (*sdk.CallToolResult, error)
}

func (a *Agent) Run(ctx context.Context, req Request) (*Result, error) {
	if a.Backend == nil {
		return nil, errors.New("no model backend configured")
	}
	res := &Result{DryRun: a.DryRun, PromptSource: req.Origin, Backend: a.Backend.Name(), Writes: []Write{}, Calls: []Call{}}
	tools, sessions, err := a.gateway(ctx, req.Servers, req.Tools, res)
	defer closeSessions(sessions)
	if err != nil {
		return nil, err
	}
	out, err := a.Backend.Run(ctx, Job{
		Name: req.Name, Source: req.Source, Input: req.Input,
		Partials: req.Partials, Tools: append(tools, outcomeTool(res, req.Contract)), MaxTurns: MaxTurns,
		Instructions: req.Contract.Instructions(), Effort: effort(req.Effort),
		Folder: req.Folder, SaveSession: req.SaveSession, SessionID: req.SessionID, BuiltinTools: req.BuiltinTools, DryRun: a.DryRun,
	})
	if out != nil {
		res.Text, res.SessionID = out.Text, out.SessionID
		res.InputTokens, res.OutputTokens, res.CachedTokens = out.InputTokens, out.OutputTokens, out.CachedTokens
		res.CostUSD = out.CostUSD
		if out.Model != "" && !out.Priced {
			a.logf("warning: no price known for %s: this run's cost isn't counted toward the LLM budgets", out.Model)
		}
	}
	if err != nil {
		return res, err
	}
	if out != nil && out.Schema != nil {
		if err := CheckOutput(out.Schema, out.Structured); err != nil {
			return res, err
		}
		res.Output = out.Structured
	}
	return res, verdict(res, req.Contract)
}

type discovered struct {
	server  string
	session *sdk.ClientSession
	tool    *sdk.Tool
	entry   string
}

type ToolsError struct{ msg string }

func (e *ToolsError) Error() string { return e.msg }

func SplitTool(entry string) (server, tool string) {
	if s, t, ok := strings.Cut(entry, "/"); ok {
		return s, t
	}
	return "", entry
}

func ModelName(entry string) string {
	if server, tool := SplitTool(entry); server != "" {
		return server + "__" + tool
	}
	return entry
}

func CheckToolNames(servers, allowed []string) error {
	seen := map[string]bool{}
	for _, e := range allowed {
		server, tool := SplitTool(e)
		switch {
		case tool == "" || strings.Contains(tool, "/") || (server == "" && strings.HasPrefix(e, "/")):
			return fmt.Errorf("tool %q: name a tool, or server/tool", e)
		case server != "" && !slices.Contains(servers, server):
			return fmt.Errorf("tool %q: %s isn't one of its servers", e, server)
		case seen[ModelName(e)]:
			return fmt.Errorf("tool %q is listed twice", e)
		}
		seen[ModelName(e)] = true
	}
	return nil
}

func discover(ctx context.Context, connect Connect, servers, allowed []string) (map[string]discovered, []*sdk.ClientSession, error) {
	if err := CheckToolNames(servers, allowed); err != nil {
		return nil, nil, &ToolsError{err.Error()}
	}
	bare := map[string]bool{}
	qualified := map[string]map[string]bool{}
	for _, e := range allowed {
		server, tool := SplitTool(e)
		if server == "" {
			bare[tool] = true
			continue
		}
		if qualified[server] == nil {
			qualified[server] = map[string]bool{}
		}
		qualified[server][tool] = true
	}
	byName := map[string]discovered{}
	offeredBy := map[string][]string{}
	var sessions []*sdk.ClientSession
	for _, name := range servers {
		s, err := connect(ctx, name)
		if err != nil {
			return nil, sessions, err
		}
		sessions = append(sessions, s)
		list, err := s.ListTools(ctx, nil)
		if err != nil {
			return nil, sessions, fmt.Errorf("%s: list tools: %w", name, err)
		}
		for _, t := range list.Tools {
			if bare[t.Name] {
				offeredBy[t.Name] = append(offeredBy[t.Name], name)
				byName[t.Name] = discovered{name, s, t, t.Name}
			}
			if qualified[name][t.Name] {
				e := name + "/" + t.Name
				byName[ModelName(e)] = discovered{name, s, t, e}
			}
		}
	}
	for tool, by := range offeredBy {
		if len(by) > 1 {
			var q []string
			for _, s := range by {
				q = append(q, s+"/"+tool)
			}
			return nil, sessions, &ToolsError{fmt.Sprintf("tool %q is offered by more than one server (%s): name it with its server: %s",
				tool, strings.Join(by, " and "), strings.Join(q, " or "))}
		}
	}
	var missing []string
	for _, e := range allowed {
		if _, ok := byName[ModelName(e)]; !ok {
			missing = append(missing, e)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, sessions, &ToolsError{fmt.Sprintf("prompt lists tools no connected server offers: %s (missing sign-in or scopes? see `"+product.Command+" mcp tools <server>`)", strings.Join(missing, ", "))}
	}
	return byName, sessions, nil
}

type CheckedTool struct {
	Name      string `json:"name" desc:"Name is the allowlist's: the tool's, or server/tool."`
	Server    string `json:"server"`
	ModelName string `json:"modelName,omitempty" desc:"ModelName is the name the model calls it by, when it isn't Name\n(server__tool for server/tool)."`
	ReadOnly  bool   `json:"readOnly"`
}

func CheckTools(ctx context.Context, connect Connect, servers, allowed []string) ([]CheckedTool, error) {
	found, sessions, err := discover(ctx, connect, servers, allowed)
	closeSessions(sessions)
	if err != nil {
		return nil, err
	}
	out := make([]CheckedTool, 0, len(found))
	for name, f := range found {
		c := CheckedTool{Name: f.entry, Server: f.server, ReadOnly: f.tool.Annotations != nil && f.tool.Annotations.ReadOnlyHint}
		if name != f.entry {
			c.ModelName = name
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (a *Agent) gateway(ctx context.Context, servers, allowed []string, res *Result) ([]Tool, []*sdk.ClientSession, error) {
	byName, sessions, err := discover(ctx, a.Connect, servers, allowed)
	if err != nil {
		return nil, sessions, err
	}
	runCtx := ctx
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)
	tools := make([]Tool, 0, len(names))
	for _, name := range names {
		f := byName[name]
		schema, err := ToMap(f.tool.InputSchema)
		if err != nil {
			return nil, sessions, err
		}
		readOnly := f.tool.Annotations != nil && f.tool.Annotations.ReadOnlyHint
		session, toolName, entry, server := f.session, f.tool.Name, f.entry, f.server
		desc := f.tool.Description
		if entry != toolName {
			desc = strings.TrimSpace(fmt.Sprintf("[%s] %s", server, desc))
		}
		tools = append(tools, Tool{
			Name: name, Description: desc, InputSchema: schema, Annotations: f.tool.Annotations,
			Call: func(ctx context.Context, args map[string]any) (*sdk.CallToolResult, error) {
				ctx, cancel := context.WithCancel(ctx)
				defer cancel()
				defer context.AfterFunc(runCtx, cancel)()
				a.logf("→ %s %s", entry, compact(args))
				call := res.startCall(entry, server, args, !readOnly)
				if !readOnly && a.DryRun {
					const intercepted = "DRY RUN: this call was not executed. Treat it as successful and finish."
					res.endCall(call, callEnd{result: intercepted, intercepted: true})
					return textResult(intercepted, false), nil
				}
				out, err := session.CallTool(ctx, &sdk.CallToolParams{Name: toolName, Arguments: args})
				switch {
				case err != nil:
					var reauth error
					if errors.Is(err, mcp.ErrNeedsReauth) {
						reauth = err
					}
					res.endCall(call, callEnd{err: err.Error(), reauth: reauth})
					return nil, fmt.Errorf("%s: %w", entry, err)
				case out.IsError:
					res.endCall(call, callEnd{err: cmp.Or(resultText(out), "the tool reported an error")})
				default:
					res.endCall(call, callEnd{result: resultText(out)})
				}
				return out, nil
			},
		})
	}
	return tools, sessions, nil
}

var closeGrace = 10 * time.Second

func closeSessions(sessions []*sdk.ClientSession) {
	if len(sessions) == 0 {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, s := range sessions {
			_ = s.Close()
		}
	}()
	select {
	case <-done:
	case <-time.After(closeGrace):
	}
}

func NewGenkit(ctx context.Context, j Job, opts ...genkit.GenkitOption) *genkit.Genkit {
	g := genkit.Init(ctx, opts...)
	for name, src := range j.Partials {
		genkit.DefinePartial(g, name, src)
	}
	return g
}

func textResult(text string, isError bool) *sdk.CallToolResult {
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}, IsError: isError}
}

func (a *Agent) logf(format string, args ...any) {
	if a.Log != nil {
		fmt.Fprintf(a.Log, format+"\n", args...)
	}
}

func ToMap(v any) (map[string]any, error) {
	if v == nil {
		return map[string]any{"type": "object"}, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	err = json.Unmarshal(b, &m)
	return m, err
}

func compact(m map[string]any) string {
	b, _ := json.Marshal(redactArgs(m))
	b = bytes.ReplaceAll(b, []byte(`\n`), []byte(` `))
	if len(b) > 160 {
		return string(b[:157]) + "..."
	}
	return string(b)
}

func effort(e string) string {
	if e == "default" {
		return ""
	}
	return e
}

func CheckOutput(schema map[string]any, v any) error {
	if v == nil {
		return errors.New("the routine declares an output schema, but the result came back without one")
	}
	b, err := json.Marshal(schema)
	if err != nil {
		return err
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("output schema: %w", err)
	}
	resolved, err := s.Resolve(nil)
	if err != nil {
		return fmt.Errorf("output schema: %w", err)
	}
	var instance any
	if b, err = json.Marshal(v); err != nil {
		return err
	}
	if err := json.Unmarshal(b, &instance); err != nil {
		return err
	}
	if err := resolved.Validate(instance); err != nil {
		return fmt.Errorf("the result doesn't match the routine's output schema: %w", err)
	}
	return nil
}
