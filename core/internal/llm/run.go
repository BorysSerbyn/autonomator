package llm

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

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
	Section      string
	Source       string
	Origin       string
	Input        map[string]any
	Tools        []string
	Servers      []string
	Fixed        Fixed
	Partials     map[string]string
	Model        string
	Effort       string
	Folder       string
	SaveSession  bool
	SessionID    string
	BuiltinTools []string
	Contract     Contract
	AppTools     []Tool
}

type Result struct {
	Text         string  `json:"text"`
	Calls        []Call  `json:"calls,omitempty" desc:"Calls are its tool calls, in order: the newest MaxCalls of them."`
	CallsNotKept int     `json:"callsNotKept,omitempty" desc:"CallsNotKept is how many of its first calls weren't kept, past MaxCalls."`
	DryRun       bool    `json:"dryRun"`
	Backend      string  `json:"backend"`
	Model        string  `json:"model,omitempty" desc:"Model is the exact model it ran on, also when its list names a family (\"haiku\") or no model;\nabsent where the provider doesn't say (Codex on its default)."`
	SessionID    string  `json:"-"`
	ToolCalls    int     `json:"toolCalls"`
	InputTokens  int     `json:"inputTokens"`
	OutputTokens int     `json:"outputTokens"`
	CachedTokens int     `json:"cachedTokens"`
	CostUSD      float64 `json:"costUsd,omitempty" desc:"CostUSD is the run's cost at API list prices: api runs on Anthropic's API only (agent CLI\nruns are on the CLI's own plan, and the app never works out a cost for them)."`
	PromptSource string  `json:"promptSource" desc:"the prompt file"`
	Output       any     `json:"output,omitempty" desc:"Output is the result in the shape the prompt declared (Dotprompt\noutput: schema), validated; absent for prompts without one."`
	Outcome      string  `json:"outcome,omitempty" desc:"Outcome is the prompt's own report when the run succeeded: done or\nnothing_to_do (a failed report fails the run). Reason says why."`
	NotAsked     bool    `json:"notAsked,omitempty" desc:"NotAsked says its model's context was too small to ask it for a report:\nit's done because what the app checks itself held."`
	Reason       string  `json:"reason,omitempty"`
	Case         string  `json:"case,omitempty" desc:"Case is the nothing-to-do case a nothing_to_do report cited (one of\nthe prompt's autonomator.outcome.nothingToDo); Evidence is what the\nreport gave as showing its outcome."`
	Evidence     string  `json:"evidence,omitempty"`

	unpriced    string
	reported    *reported
	reauth      error
	lastWrites  []lastWrite
	succeeded   []string
	resultBytes int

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
	Model        string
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
	Unpriced                                bool
	Schema                                  map[string]any
	Structured                              any
	SessionID                               string
	Unfinished                              string
}

type Tool struct {
	Name        string
	Description string
	InputSchema map[string]any
	Annotations *sdk.ToolAnnotations
	Call        func(ctx context.Context, args map[string]any) (*sdk.CallToolResult, error)
}

func (t Tool) definition() *sdk.Tool {
	return &sdk.Tool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema, Annotations: t.Annotations}
}

func (a *Agent) Run(ctx context.Context, req Request) (*Result, error) {
	if a.Backend == nil {
		return nil, errors.New("no provider to run on")
	}
	res := &Result{DryRun: a.DryRun, PromptSource: req.Origin, Backend: a.Backend.Name(), Calls: []Call{}}
	tools, sessions, err := a.gateway(ctx, req, res)
	defer closeSessions(sessions)
	if err != nil {
		return nil, err
	}
	asks, instructions := AsksOutcome(a.Backend), ""
	if asks {
		tools, instructions = append(tools, outcomeTool(res, req.Contract)), req.Contract.Instructions()
	}
	out, err := a.Backend.Run(ctx, Job{
		Name: req.Name, Source: req.Source, Input: asText(req.Input).(map[string]any),
		Partials: req.Partials, Tools: tools, MaxTurns: MaxTurns,
		Instructions: instructions, Model: req.Model, Effort: req.Effort,
		Folder: req.Folder, SaveSession: req.SaveSession, SessionID: req.SessionID, BuiltinTools: req.BuiltinTools, DryRun: a.DryRun,
	})
	if out != nil {
		res.Text, res.SessionID = out.Text, out.SessionID
		res.InputTokens, res.OutputTokens, res.CachedTokens = out.InputTokens, out.OutputTokens, out.CachedTokens
		res.CostUSD, res.Model = out.CostUSD, out.Model
		if out.Unpriced {
			res.unpriced = out.Model
			a.logf("warning: no price known for %s: this run's cost isn't counted toward the LLM budgets", out.Model)
		}
	}
	if err != nil {
		return res, err
	}
	if out != nil && out.Unfinished != "" && (!asks || out.Schema != nil) {
		return res, cmp.Or(toolsFailed(res), error(&RunFailedError{Says: said.T("the ", said.NounOf(req.Section), "'s answer isn't whole: "+out.Unfinished)}))
	}
	if out != nil && out.Schema != nil {
		if err := CheckOutput(out.Schema, out.Structured, req.Section); err != nil {
			return res, err
		}
		res.Output = out.Structured
	}
	if !asks {
		return res, unasked(res, req.Contract, req.Section)
	}
	return res, verdict(res, req.Contract, req.Section)
}

func (r *Result) Unpriced() string { return r.unpriced }

type discovered struct {
	server string
	call   func(ctx context.Context, args map[string]any) (*sdk.CallToolResult, error)
	tool   *sdk.Tool
	entry  string
	held   held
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

func discover(ctx context.Context, connect Connect, req Request) (map[string]discovered, []*sdk.ClientSession, error) {
	if err := CheckToolNames(req.Servers, req.Tools); err != nil {
		return nil, nil, &ToolsError{err.Error()}
	}
	offered := map[string][]*sdk.Tool{}
	sessionOf := map[string]*sdk.ClientSession{}
	var sessions []*sdk.ClientSession
	for _, name := range req.Servers {
		s, err := connect(ctx, name)
		if err != nil {
			return nil, sessions, err
		}
		sessions = append(sessions, s)
		list, err := s.ListTools(ctx, nil)
		if err != nil {
			return nil, sessions, fmt.Errorf("%s: list tools: %w", name, err)
		}
		offered[name], sessionOf[name] = list.Tools, s
	}
	byName, err := match(req.Servers, offered, req.Tools, req.Fixed, req.AppTools)
	for name, d := range byName {
		if session := sessionOf[d.server]; session != nil {
			toolName := d.tool.Name
			d.call = func(ctx context.Context, args map[string]any) (*sdk.CallToolResult, error) {
				return session.CallTool(ctx, &sdk.CallToolParams{Name: toolName, Arguments: args})
			}
		}
		byName[name] = d
	}
	return byName, sessions, err
}

func match(servers []string, offered map[string][]*sdk.Tool, allowed []string, fixed Fixed, app []Tool) (map[string]discovered, error) {
	byName := map[string]discovered{}
	bare := map[string]bool{}
	qualified := map[string]map[string]bool{}
	for _, e := range allowed {
		server, tool := SplitTool(e)
		if i := slices.IndexFunc(app, func(t Tool) bool { return t.Name == tool }); server == "" && i >= 0 {
			byName[tool] = discovered{tool: app[i].definition(), call: app[i].Call, entry: tool}
			continue
		}
		if server == "" {
			bare[tool] = true
			continue
		}
		if qualified[server] == nil {
			qualified[server] = map[string]bool{}
		}
		qualified[server][tool] = true
	}
	offeredBy := map[string][]string{}
	for _, name := range servers {
		for _, t := range offered[name] {
			if bare[t.Name] {
				offeredBy[t.Name] = append(offeredBy[t.Name], name)
				byName[t.Name] = discovered{server: name, tool: t, entry: t.Name}
			}
			if qualified[name][t.Name] {
				e := name + "/" + t.Name
				byName[ModelName(e)] = discovered{server: name, tool: t, entry: e}
			}
		}
	}
	for tool, by := range offeredBy {
		if len(by) > 1 {
			var q []string
			for _, s := range by {
				q = append(q, s+"/"+tool)
			}
			return nil, &ToolsError{fmt.Sprintf("tool %q is offered by more than one server (%s): name it with its server: %s",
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
		return nil, &ToolsError{fmt.Sprintf("prompt lists tools no connected server offers: %s (missing sign-in or scopes? see `"+product.Command+" mcp tools <server>`)", strings.Join(missing, ", "))}
	}
	return byName, holdAll(byName, fixed)
}

func MatchTools(servers []string, offered map[string][]*sdk.Tool, allowed []string, fixed Fixed, app []Tool) ([]mcp.Tool, error) {
	found, err := match(servers, offered, allowed, fixed, app)
	if err != nil {
		return nil, err
	}
	return checked(found), nil
}

func checked(found map[string]discovered) []mcp.Tool {
	out := make([]mcp.Tool, 0, len(found))
	for name, f := range found {
		c := mcp.Tool{Name: f.entry, Server: f.server, ReadOnly: mcp.ToolOf(f.tool).ReadOnly}
		if name != f.entry {
			c.ModelName = name
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (a *Agent) gateway(ctx context.Context, req Request, res *Result) ([]Tool, []*sdk.ClientSession, error) {
	byName, sessions, err := discover(ctx, a.Connect, req)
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
		readOnly := f.tool.Annotations != nil && f.tool.Annotations.ReadOnlyHint
		do, toolName, entry, server, held := f.call, f.tool.Name, f.entry, f.server, f.held
		desc := f.tool.Description
		if entry != toolName {
			desc = strings.TrimSpace(fmt.Sprintf("[%s] %s", server, desc))
		}
		tools = append(tools, Tool{
			Name: name, Description: held.describe(desc), InputSchema: held.schema, Annotations: f.tool.Annotations,
			Call: func(ctx context.Context, args map[string]any) (*sdk.CallToolResult, error) {
				ctx, cancel := context.WithCancel(ctx)
				defer cancel()
				defer context.AfterFunc(runCtx, cancel)()
				sent, refused := held.sent(args)
				if refused != nil {
					a.logf("→ %s %s refused: %v", entry, compact(args), refused)
					res.endCall(res.startCall(entry, server, args, !readOnly), callEnd{err: refused.Error()})
					return textResult(refused.Error(), true), nil
				}
				a.logf("→ %s %s", entry, compact(sent))
				call := res.startCall(entry, server, sent, !readOnly)
				if !readOnly && a.DryRun {
					const intercepted = "DRY RUN: this call was not executed. Treat it as successful and finish."
					res.endCall(call, callEnd{result: intercepted, intercepted: true})
					return textResult(intercepted, false), nil
				}
				out, err := do(ctx, sent)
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

var markers = regexp.MustCompile(`<<<dotprompt:|<{1,2}$|<<<[dotprm]*$`)

func asText(v any) any {
	text := func(s string) string {
		return markers.ReplaceAllStringFunc(s, func(m string) string { return strings.ReplaceAll(m, "<", "&lt;") })
	}
	switch x := v.(type) {
	case string:
		return text(x)
	case []string:
		out := make([]string, len(x))
		for i, s := range x {
			out[i] = text(s)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = asText(v)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, v := range x {
			out[text(k)] = asText(v)
		}
		return out
	}
	return v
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

func CheckOutput(schema map[string]any, v any, section string) error {
	if v == nil {
		return said.Errorf("the %s declares an output schema, but the result came back without one", said.NounOf(section))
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
		return fmt.Errorf("%w: %w", said.Errorf("the result doesn't match the %s's output schema", said.NounOf(section)), err)
	}
	return nil
}
