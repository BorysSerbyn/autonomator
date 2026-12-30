package codex

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

type codex0_171_0 struct{}

func (codex0_171_0) Since() llm.Version { return llm.MustVersion("0.171.0") }

const codexTokenEnv = "AUTONOMATOR_MCP_TOKEN"

func (codex0_171_0) ExecArgs(r Run) []string {
	sandbox := "read-only"
	if r.Builtins[codexWrite] {
		sandbox = "workspace-write"
	}
	args := []string{
		"exec", "--json",
		"--ignore-user-config", "--ignore-rules",
		"--skip-git-repo-check",
		"--sandbox", sandbox,
	}
	if !r.SaveSession {
		args = append(args, "--ephemeral")
	}
	if r.Model != "" {
		args = append(args, "--model", r.Model)
	}
	if r.SchemaFile != "" {
		args = append(args, "--output-schema", r.SchemaFile)
	}
	webSearch := "disabled"
	if r.Builtins[codexWebSearch] {
		webSearch = "live"
	}
	mcp := "mcp_servers." + r.MCP.Name + "."
	config := []string{
		`approval_policy="never"`,
		"developer_instructions=" + tomlString(r.Instructions),
		"project_doc_max_bytes=0",
		`history.persistence="none"`,
		"check_for_update_on_startup=false",
		"analytics.enabled=false",
		"web_search=" + tomlString(webSearch),
		"features.shell_tool=" + fmt.Sprint(r.Builtins[codexShell]),
		"features.view_image=" + fmt.Sprint(r.Builtins[codexViewImage]),
		"features.apps=false", "features.plugins=false", "features.tool_suggest=false",
		"features.multi_agent=false", "features.image_generation=false", "features.browser_use=false",
		"features.computer_use=false", "features.in_app_browser=false", "features.memories=false",
		"features.goals=false", "features.hooks=false",
		"skills.include_instructions=false", "skills.bundled.enabled=false",
		"tools.experimental_request_user_input.enabled=false",
		mcp + "url=" + tomlString(r.MCP.URL),
		mcp + "bearer_token_env_var=" + tomlString(codexTokenEnv),
		mcp + "required=true",
		mcp + `default_tools_approval_mode="approve"`,
		mcp + `omit_tools_from=["deferred"]`,
		mcp + fmt.Sprintf("tool_timeout_sec=%.1f", r.ToolTimeout.Seconds()),
	}
	if r.Builtins[codexNetwork] {
		config = append(config, "sandbox_workspace_write.network_access=true")
	}
	if r.Effort != "" {
		config = append(config, "model_reasoning_effort="+tomlString(r.Effort))
	}
	for _, kv := range config {
		args = append(args, "--config", kv)
	}
	return append(args, "-")
}

func (codex0_171_0) ExecEnv(base []string, mcpToken string) []string {
	var env []string
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "CODEX_API_KEY", "OPENAI_API_KEY", codexTokenEnv:
			continue
		}
		env = append(env, kv)
	}
	return append(env, codexTokenEnv+"="+mcpToken)
}

func (codex0_171_0) Efforts() []string { return []string{"low", "medium", "high", "xhigh", "max"} }

const (
	codexShell     = "shell"
	codexWrite     = "write"
	codexNetwork   = "network"
	codexWebSearch = "web_search"
	codexViewImage = "view_image"
)

var codexBuiltins0_171_0 = llm.BuiltinSet{Tools: []llm.BuiltinTool{
	{Name: codexShell, Allows: "running commands, in Codex's sandbox (read-only without write)", ReadOnly: true},
	{Name: codexWrite, Allows: "commands and Codex's file edits changing files in the run's folder"},
	{Name: codexNetwork, Allows: "commands reaching the network (with write)"},
	{Name: codexWebSearch, Allows: "searching the web", ReadOnly: true, WebOnly: true},
	{Name: codexViewImage, Allows: "looking at image files", ReadOnly: true},
}}

func (codex0_171_0) Builtins() *llm.BuiltinSet { return &codexBuiltins0_171_0 }

func (codex0_171_0) AllowBuiltins(names []string, dryRun bool) (map[string]bool, error) {
	set := &codexBuiltins0_171_0
	allowed := map[string]bool{}
	for _, n := range names {
		if !set.Known(n) {
			return nil, fmt.Errorf("builtinTools: %q isn't a Codex built-in tool (%s)", n, strings.Join(set.Names(), ", "))
		}
		allowed[n] = true
	}
	if allowed[codexNetwork] && !allowed[codexWrite] {
		return nil, errors.New("builtinTools: network needs write too (Codex's read-only sandbox has no network)")
	}
	if dryRun {
		for n := range allowed {
			if !set.ReadOnly(n) {
				delete(allowed, n)
			}
		}
	}
	return allowed, nil
}

func (codex0_171_0) ProjectInstructions() string                       { return "AGENTS.md" }
func (codex0_171_0) OutputSchema(schema map[string]any) map[string]any { return strictSchema(schema) }

func (codex0_171_0) Structured(schema map[string]any, final string) (any, error) {
	var v any
	if err := json.Unmarshal([]byte(final), &v); err != nil {
		return nil, err
	}
	return dropOptionalNulls(schema, v), nil
}

func (codex0_171_0) Events(stdout []byte) Events {
	var out Events
	sc := bufio.NewScanner(bytes.NewReader(stdout))
	sc.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)
	for sc.Scan() {
		var e codexEvent
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		switch e.Type {
		case "thread.started":
			out.SessionID = e.ThreadID
		case "item.completed":
			if e.Item != nil && e.Item.Type == "agent_message" {
				out.Final = e.Item.Text
			}
		case "turn.completed":
			out.Completed = true
			if u := e.Usage; u != nil {
				out.InputTokens += u.InputTokens
				out.CachedTokens += u.CachedInputTokens
				out.OutputTokens += u.OutputTokens
			}
		case "turn.failed":
			if e.Error != nil {
				out.Failed = e.Error.Message
			}
		case "error":
			out.LastError = e.Message
		}
	}
	return out
}

func (codex0_171_0) RunError(msg string) error { return codexError(msg) }
func (codex0_171_0) LoginCommand() string      { return "codex login" }

func (codex0_171_0) LoginArgs() []string { return []string{"login"} }

func (codex0_171_0) LoginStatusArgs() []string {
	return []string{"--config", `cli_auth_credentials_store="file"`, "login", "status"}
}

func (codex0_171_0) LoginProblem(output string, exitedZero bool) string {
	if exitedZero {
		return ""
	}
	if text := strings.TrimSpace(output); text != "" {
		return text
	}
	return "not signed in"
}

type codexEvent struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Message  string `json:"message"`
	Item     *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"item"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Usage *struct {
		InputTokens       int `json:"input_tokens"`
		CachedInputTokens int `json:"cached_input_tokens"`
		OutputTokens      int `json:"output_tokens"`
	} `json:"usage"`
}

func codexError(msg string) error {
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "required mcp servers failed to initialize"):
		return fmt.Errorf("%w: %s", errors.New("codex: the prompt's tools couldn't be reached"), msg)
	case strings.Contains(low, "usage limit") || strings.Contains(low, "quota exceeded"):
		return fmt.Errorf("codex: Codex's usage limit is reached: %s", msg)
	case strings.Contains(low, "not logged in") || strings.Contains(low, "401") || strings.Contains(low, "unauthorized"):
		return fmt.Errorf("codex: %s (sign in by running `codex login`)", msg)
	}
	return fmt.Errorf("codex: %s", msg)
}

func (codex0_171_0) StderrError(stderr string) string {
	s := strings.TrimSpace(stderr)
	if i := strings.LastIndex(s, "Error: "); i >= 0 && (i == 0 || s[i-1] == '\n') {
		s = s[i+len("Error: "):]
	} else if len(s) > 2000 {
		s = "…" + s[len(s)-2000:]
	}
	if len(s) > 600 {
		s = s[:600] + "…"
	}
	return s
}

func strictSchema(s map[string]any) map[string]any {
	if alts, ok := s["anyOf"].([]any); ok && allTyped(alts) {
		s = map[string]any{"anyOf": alts, "description": s["description"]}
		if s["description"] == nil {
			delete(s, "description")
		}
	}
	out := make(map[string]any, len(s)+2)
	for k, v := range s {
		out[k] = v
	}
	for _, k := range []string{"items", "not"} {
		if sub, ok := s[k].(map[string]any); ok {
			out[k] = strictSchema(sub)
		}
	}
	strictEach := func(e any) any {
		if sub, ok := e.(map[string]any); ok {
			return strictSchema(sub)
		}
		return e
	}
	for _, k := range []string{"anyOf", "oneOf", "allOf", "prefixItems"} {
		if list, ok := s[k].([]any); ok {
			subs := make([]any, len(list))
			for i, e := range list {
				subs[i] = strictEach(e)
			}
			out[k] = subs
		}
	}
	for _, k := range []string{"$defs", "definitions"} {
		if defs, ok := s[k].(map[string]any); ok {
			subs := make(map[string]any, len(defs))
			for name, e := range defs {
				subs[name] = strictEach(e)
			}
			out[k] = subs
		}
	}
	props, ok := s["properties"].(map[string]any)
	if !ok {
		return out
	}
	required := stringList(s["required"])
	strict := make(map[string]any, len(props))
	names := make([]string, 0, len(props))
	for name, p := range props {
		names = append(names, name)
		strict[name] = p
		if pm, ok := p.(map[string]any); ok {
			pm = strictSchema(pm)
			strict[name] = pm
			if !slices.Contains(required, name) && !nullable(pm) {
				strict[name] = map[string]any{"anyOf": []any{pm, map[string]any{"type": "null"}}}
			}
		}
	}
	slices.Sort(names)
	out["properties"], out["required"] = strict, names
	if _, set := out["additionalProperties"]; !set {
		out["additionalProperties"] = false
	}
	return out
}

func nullable(s map[string]any) bool {
	switch t := s["type"].(type) {
	case string:
		return t == "null"
	case []any:
		return slices.Contains(t, any("null"))
	}
	alts, _ := s["anyOf"].([]any)
	return slices.ContainsFunc(alts, func(a any) bool {
		m, ok := a.(map[string]any)
		return ok && nullable(m)
	})
}

func allTyped(alts []any) bool {
	for _, a := range alts {
		if m, ok := a.(map[string]any); !ok || m["type"] == nil {
			return false
		}
	}
	return len(alts) > 0
}

func stringList(v any) []string {
	var out []string
	switch t := v.(type) {
	case []string:
		out = t
	case []any:
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

func dropOptionalNulls(schema map[string]any, v any) any {
	switch t := v.(type) {
	case map[string]any:
		props, _ := schema["properties"].(map[string]any)
		required := stringList(schema["required"])
		for k, e := range t {
			ps, _ := props[k].(map[string]any)
			if e == nil && props != nil && !slices.Contains(required, k) && (ps == nil || !nullable(ps)) {
				delete(t, k)
				continue
			}
			if ps != nil {
				t[k] = dropOptionalNulls(ps, e)
			}
		}
	case []any:
		if items, ok := schema["items"].(map[string]any); ok {
			for i, e := range t {
				t[i] = dropOptionalNulls(items, e)
			}
		}
	}
	return v
}

func tomlString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.ReplaceAll(strings.TrimSuffix(buf.String(), "\n"), "\x7f", `\u007f`)
}

func (codex0_171_0) MCPTable(name string, r llm.MCPRegistration) string {
	return fmt.Sprintf("\n[mcp_servers.%s]\nurl = %s\nhttp_headers_helper = %s\ntool_timeout_sec = %d\n",
		name, tomlString(r.URL), tomlString(r.Helper), int(llm.ToolCallTimeout.Seconds()))
}

func (codex0_171_0) MCPRemoveArgs(name string) []string { return []string{"mcp", "remove", name} }
func (codex0_171_0) MCPServer(config []byte, name string) (s llm.MCPServer, ok bool) {
	in := false
	for _, line := range strings.Split(string(config), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			table := strings.NewReplacer(`"`, "", " ", "", "[", "", "]", "").Replace(line)
			in = table == "mcp_servers."+name
			ok = ok || in
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !in || !found {
			continue
		}
		switch strings.TrimSpace(key) {
		case "url":
			s.URL = tomlValue(value)
		case "http_headers_helper":
			s.Helper = tomlValue(value)
		}
	}
	return s, ok
}

func tomlValue(v string) string {
	v = strings.TrimSpace(v)
	if literal, ok := strings.CutPrefix(v, "'"); ok {
		literal, _, _ = strings.Cut(literal, "'")
		return literal
	}
	var s string
	_ = json.NewDecoder(strings.NewReader(v)).Decode(&s)
	return s
}
