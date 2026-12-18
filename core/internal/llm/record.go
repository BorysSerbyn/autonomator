package llm

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	CallResultCap = 4 << 10
	RunResultCap  = 64 << 10
	CallArgsCap   = 16 << 10
	MaxCalls      = 200
)

type Call struct {
	Tool        string         `json:"tool" desc:"Tool is the prompt's name for it (server/tool when it names the\nserver); report_outcome for the prompt's report."`
	Server      string         `json:"server,omitempty" desc:"Server is the server offering it (absent for report_outcome)."`
	Args        map[string]any `json:"args" desc:"Args are its arguments; absent past CallArgsCap, when ArgsSize is their\nsize in bytes."`
	ArgsSize    int            `json:"argsSize,omitempty"`
	Write       bool           `json:"write" desc:"Write is whether the tool can change things (not read-only): such\ncalls are intercepted in dry runs, and are also listed in Writes."`
	At          *time.Time     `json:"at,omitempty" desc:"At is when it was made."`
	Result      string         `json:"result,omitempty" desc:"Result is what the tool returned (its text; other content as a\nplaceholder), clipped (Truncated) past CallResultCap, or past what's\nleft of RunResultCap; absent when it failed or returned nothing."`
	Error       string         `json:"error,omitempty" desc:"Error is the tool's error, when the call failed."`
	Truncated   bool           `json:"truncated,omitempty" desc:"Truncated says Result (or Error) was clipped; ResultSize is then its\nsize in bytes before it was."`
	ResultSize  int            `json:"resultSize,omitempty"`
	Intercepted bool           `json:"intercepted,omitempty" desc:"Intercepted is a write a dry run didn't make (it counts as done)."`
	Clipped     string         `json:"clipped,omitempty" desc:"Clipped says, in words, how much of a clipped Result (or Error) was\nkept; set where a record is shown, never kept in it."`

	ended bool
}

type callEnd struct {
	result, err string
	intercepted bool
	reauth      error
}

func (r *Result) startCall(tool, server string, args map[string]any, isWrite bool) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	kept, size := cappedArgs(redactArgs(args))
	r.ToolCalls++
	r.Calls = append(r.Calls, Call{Tool: tool, Server: server, Args: kept, ArgsSize: size, Write: isWrite, At: &now})
	call := len(r.Calls) - 1
	if isWrite {
		r.Writes = append(r.Writes, Write{Tool: tool, Server: server, Args: kept})
		r.writeOf = append(r.writeOf, call)
	}
	return call
}

func (r *Result) endCall(call int, e callEnd) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e.reauth != nil && r.reauth == nil {
		r.reauth = e.reauth
	}
	c := &r.Calls[call]
	c.ended, c.Intercepted = true, e.intercepted
	if e.err != "" {
		text := Redact(e.err)
		if len(text) > CallResultCap {
			c.Truncated, c.ResultSize = true, len(text)
			text = clip(text, CallResultCap)
		}
		c.Error = text
	} else if e.result != "" {
		text := Redact(e.result)
		limit := min(CallResultCap, max(RunResultCap-r.kept, 0))
		if len(text) > limit {
			c.Truncated, c.ResultSize = true, len(text)
			text = clip(text, limit)
		}
		r.kept += len(text)
		c.Result = text
	}
	for i, at := range r.writeOf {
		if at == call {
			r.Writes[i].Error = c.Error
		}
	}
}

func (r *Result) CapCalls() {
	if over := len(r.Calls) - MaxCalls; over > 0 {
		r.CallsNotKept += over
		r.Calls = r.Calls[over:]
	}
}

func cappedArgs(args map[string]any) (map[string]any, int) {
	if b, err := json.Marshal(args); err == nil && len(b) > CallArgsCap {
		return nil, len(b)
	}
	return args, 0
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func resultText(out *sdk.CallToolResult) string {
	if out == nil {
		return ""
	}
	var parts []string
	for _, c := range out.Content {
		switch c := c.(type) {
		case *sdk.TextContent:
			parts = append(parts, c.Text)
		case *sdk.ImageContent:
			parts = append(parts, "[image "+c.MIMEType+"]")
		case *sdk.AudioContent:
			parts = append(parts, "[audio "+c.MIMEType+"]")
		case *sdk.ResourceLink:
			parts = append(parts, "[resource "+c.URI+"]")
		case *sdk.EmbeddedResource:
			if c.Resource != nil && c.Resource.Text != "" {
				parts = append(parts, c.Resource.Text)
			} else if c.Resource != nil {
				parts = append(parts, "[resource "+c.Resource.URI+"]")
			}
		default:
			parts = append(parts, fmt.Sprintf("[%T]", c))
		}
	}
	if len(parts) == 0 && out.StructuredContent != nil {
		if b, err := json.Marshal(out.StructuredContent); err == nil {
			return string(b)
		}
	}
	return strings.Join(parts, "\n")
}

var (
	secretKeyRE = regexp.MustCompile(`(?i)^(?:access[_-]?token|refresh[_-]?token|id[_-]?token|auth[_-]?token|token|api[_-]?key|apikey|` +
		`client[_-]?secret|secret|password|passwd|authorization|cookie|private[_-]?key)$`)
	secretPairRE = regexp.MustCompile(`(?i)(["']?\b(?:access[_-]?token|refresh[_-]?token|id[_-]?token|auth[_-]?token|token|api[_-]?key|apikey|` +
		`client[_-]?secret|secret|password|passwd|authorization)\b["']?\s*[:=]\s*["']?)(?:bearer\s+)?[^\s"',;&}]{6,}`)
	secretTokenREs = []*regexp.Regexp{
		regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`),
		regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+[A-Za-z0-9._~+/=-]{12,}`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`),
		regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}`),
		regexp.MustCompile(`\bxox[a-z]-[A-Za-z0-9-]{10,}`),
		regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})`),
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`),
	}
)

const Redacted = "[redacted]"

func Redact(s string) string {
	s = secretPairRE.ReplaceAllString(s, "${1}"+Redacted)
	for _, re := range secretTokenREs {
		s = re.ReplaceAllString(s, Redacted)
	}
	return s
}

func redactArgs(args map[string]any) map[string]any {
	if args == nil {
		return nil
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		if secretKeyRE.MatchString(k) {
			out[k] = Redacted
			continue
		}
		out[k] = redactValue(v)
	}
	return out
}

func redactValue(v any) any {
	switch v := v.(type) {
	case string:
		return Redact(v)
	case map[string]any:
		return redactArgs(v)
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = redactValue(x)
		}
		return out
	}
	return v
}

func (r *Result) Summary() string {
	cost := ""
	if r.CostUSD > 0 {
		cost = fmt.Sprintf(" · $%.4f at API prices", r.CostUSD)
	}
	return fmt.Sprintf("%s · %d tool calls · %d input tokens (%d cached) · %d output tokens%s · prompt: %s",
		r.Backend, r.ToolCalls, r.InputTokens, r.CachedTokens, r.OutputTokens, cost, r.PromptSource)
}
