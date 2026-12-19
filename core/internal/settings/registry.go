package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Type string

const (
	TypeBool     Type = "bool"
	TypeInt      Type = "int"
	TypeNumber   Type = "number"
	TypePercent  Type = "percent"
	TypeDuration Type = "duration"
	TypeCron     Type = "cron"
	TypeEnum     Type = "enum"
	TypeString   Type = "string"
	TypePath     Type = "path"
	TypeList     Type = "list"
)

var Types = []Type{TypeBool, TypeInt, TypeNumber, TypePercent, TypeDuration, TypeCron, TypeEnum, TypeString, TypePath, TypeList}

func (t Type) Valid() bool { return slices.Contains(Types, t) }

type Setting struct {
	Key            string            `json:"key"`
	Type           Type              `json:"type"`
	Default        any               `json:"default"`
	Description    string            `json:"description"`
	Unit           string            `json:"unit,omitempty"`
	Enum           []string          `json:"enum,omitempty"`
	EnumHelp       map[string]string `json:"enumHelp,omitempty" desc:"EnumHelp says in a line what each enum value means, for choosing one:\nsetup lists them, the Settings window shows the selected one's."`
	Min            *float64          `json:"min,omitempty"`
	Max            *float64          `json:"max,omitempty"`
	NotImplemented bool              `json:"notImplemented,omitempty" desc:"NotImplemented marks a setting declared ahead of the feature that uses it:\nit can be set, but has no effect yet."`
	Backend        string            `json:"backend,omitempty" desc:"Backend is the llm.backend it applies to; empty: every backend."`
}

const OllamaURL = "http://localhost:11434/v1"

const PingsPort = "pings.port"

func ptr(f float64) *float64 { return &f }

var Registry = []Setting{
	{
		Key: "llm.backend", Type: TypeEnum, Default: "api", Enum: []string{"claude-code", "api", "codex", "none"},
		Description: "What runs your prompts.",
		EnumHelp: map[string]string{
			"claude-code": "Claude Code on your Claude subscription (recommended)",
			"api":         "A model API with your key: Anthropic's, paid per token, or any OpenAI-compatible server, hosted or your own (llm.api.url)",
			"codex":       "OpenAI's Codex CLI (experimental, untested)",
			"none":        "No model: only programs and streams run",
		},
	},
	{
		Key: "llm.api.url", Type: TypeString, Default: "https://api.anthropic.com", Backend: "api",
		Description: "The model API the api backend runs prompts on. Anthropic's API (the default) speaks its own protocol " +
			"and its runs count toward the llm.budget.* budgets at list prices; any other URL speaks the OpenAI-compatible " +
			"one: OpenAI's (https://api.openai.com/v1), DeepSeek, Kimi, or your own server such as Ollama " +
			"(http://localhost:11434/v1), llama.cpp's llama-server, vLLM or LM Studio (experimental, untested); those runs " +
			"have no list price. Its key: `auth login api` (Ollama needs none).",
	},
	{
		Key: "llm.api.model", Type: TypeString, Default: "", Backend: "api",
		Description: "The model prompts run on with the api backend: its name on llm.api.url (e.g. claude-sonnet-5-5, " +
			"gpt-5.5, qwen3:8b). It replaces the model a prompt names, unless that's one named for llm.api.url's protocol " +
			"(anthropic/<model> on Anthropic's API; openai/<model> on any other, so a model whose name has a slash is " +
			"written openai/org/model, e.g. openai/hf.co/org/model). Empty: each prompt's own.",
	},
	{
		Key: "llm.api.keep-alive", Type: TypeString, Default: "1m", Backend: "api",
		Description: "How long an OpenAI-compatible server keeps the model loaded after the last request from anyone, sent " +
			"with each request (Ollama's keep_alive; other servers ignore it). 0 unloads after each request; empty leaves " +
			"the server's own.",
	},
	{
		Key: "llm.usage-limit", Type: TypePercent, Default: 90.0, Min: ptr(0), Max: ptr(100), Unit: "%", Backend: "claude-code",
		Description: "Scheduled runs don't start while the Claude plan's 5-hour or weekly usage is above this share " +
			"(they're recorded as skipped); runs started by hand still run. A run that hits the plan's limit stops " +
			"scheduled runs until it resets.",
	},
	{
		Key: "llm.budget.window", Type: TypeDuration, Default: "5h", Backend: "api",
		Description: "Length of the rolling short budget window (runs on Anthropic's API), at most 7 days.",
	},
	{
		Key: "llm.budget.window-usd", Type: TypeNumber, Default: 2.0, Min: ptr(0), Unit: "USD", Backend: "api",
		Description: "Spend on Anthropic's API allowed in the rolling short window (0: no limit); past it, scheduled runs don't start.",
	},
	{
		Key: "llm.budget.weekly-usd", Type: TypeNumber, Default: 20.0, Min: ptr(0), Unit: "USD", Backend: "api",
		Description: "Spend on Anthropic's API allowed in the rolling 7 days (0: no limit); past it, scheduled runs don't start.",
	},
	{
		Key: "history.retention-days", Type: TypeInt, Default: 90, Min: ptr(1), Unit: "days",
		Description: "How long run history and logs are kept (an automation whose runs stand alone keeps those in its catch-up-window besides).",
	},
	{
		Key: "history.max-runs", Type: TypeInt, Default: 10000, Min: ptr(100), Unit: "runs",
		Description: "How many runs of each automation history keeps, the newest (one whose runs stand alone keeps those in its catch-up-window besides).",
	},
	{
		Key: "notifications.max-kept", Type: TypeInt, Default: 200, Min: ptr(50), Unit: "notifications",
		Description: "How many of the app's notifications are kept, the newest (those waiting to be acknowledged " +
			"are kept besides, until acknowledged).",
	},
	{
		Key: "notifications.retention-days", Type: TypeInt, Default: 30, Min: ptr(1), Unit: "days",
		Description: "How long the app's notifications are kept (those waiting to be acknowledged are kept " +
			"until acknowledged).",
	},
	{
		Key: "runs.failure-notifications", Type: TypeBool, Default: true,
		Description: "Notify me when a prompt, program or stream turns red, once until it's well again (clicking one opens " +
			"what it's about: the run, if it's about one).",
	},
	{
		Key: "mcp.connect", Type: TypeBool, Default: true,
		Description: "Connect Claude Code or Codex, when it's the backend, to the app's MCP server, so its sessions can " +
			"use the app: the daemon adds the server to its config when it's missing. Off, its config is left as it is.",
	},
	{
		Key: PingsPort, Type: TypeInt, Default: 0, Min: ptr(0), Max: ptr(65535),
		Description: "The port the daemon takes pings on, on 127.0.0.1 only, while an automation that's on listens to " +
			"the pings stream: each has its own URL there (`automations show`). 0 takes a port of this user's own, " +
			"between 20000 and 29999 and the same each time, so two users of one computer don't take the same one.",
	},
	{
		Key: "apps.keep-open", Type: TypeBool, Default: true,
		Description: "Keep open the apps that prompts, programs and streams need (iMCP, say): the daemon runs an app's " +
			"start script when it isn't running and something that's on needs it. Off, a closed one stays closed until " +
			"a run opens the apps it needs first.",
	},
	{
		Key: "remotes.other-apps", Type: TypeBool, Default: true,
		Description: "Whether a remote can be another app built on the same engine, when it speaks the same protocol. " +
			"Off, only this app.",
	},
	{
		Key: "update.auto", Type: TypeBool, Default: true,
		Description: "Install new releases by themselves, as soon as nothing is running (the daemon checks " +
			"every hour). " +
			"A notification says when one is installed, or failed.",
	},
	{
		Key: "update.source-dir", Type: TypeString, Default: "",
		Description: "Source checkout `update` builds from when no published release has a download for this machine. " +
			"Empty: the checkout this build came from.",
	},
	{
		Key: "memories.max-chars", Type: TypeInt, Default: 4000, Min: ptr(200), Unit: "characters",
		Description: "How much each memories file may hold (the shared one, and each prompt's own): " +
			"what a run's prompt gets, kept small. Past it, `memory add` asks to compact first.",
	},
}

const (
	EachRunSupersedes  = "supersedes-previous"
	EachRunStandsAlone = "stands-alone"
)

var (
	eachRunField = Field{
		Name: "each-run", Type: TypeEnum, Default: EachRunSupersedes, Enum: []string{EachRunSupersedes, EachRunStandsAlone},
		Description: "supersedes-previous: a run that works makes the earlier ones that didn't irrelevant (its health is its " +
			"last run's). stands-alone: each run's result is its own, so every occurrence within its catch-up-window " +
			"without a successful run is a gap, until a run of it succeeds or I dismiss it.",
	}
	catchUpWindowField = Field{
		Name: "catch-up-window", Type: TypeDuration, Default: "14d",
		Description: "How far back an occurrence can be a gap (each-run stands-alone); older ones stay in its history.",
	}
)

type Field struct {
	Name        string
	Type        Type
	Default     any
	Description string
	Unit        string
	Enum        []string
	Min, Max    *float64
}

var EnabledFields = []Field{{
	Name: "enabled", Type: TypeBool, Default: true,
	Description: "Whether it runs: on its schedule, or when its events come.",
}}

var ScheduleEnabled = []Field{{
	Name: "enabled", Type: TypeBool, Default: true,
	Description: "Whether it runs on its schedule.",
}}

var EventEnabled = []Field{{
	Name: "enabled", Type: TypeBool, Default: true,
	Description: "Whether it runs when its events come.",
}}

var ScheduleFields = []Field{
	{
		Name: "schedule", Type: TypeCron,
		Description: "When it runs (cron, local time). Without one it runs only by hand.",
	},
	{
		Name: "staleness", Type: TypeDuration, Default: "1h",
		Description: "How late a missed run may still run before it's recorded as missed.",
	},
}

var EventFields = []Field{
	{
		Name: "staleness", Type: TypeDuration, Default: "10m",
		Description: "How old an event may be when it would run (its at time); an older one is dropped, " +
			"e.g. one that happened while the computer slept.",
	},
	{
		Name: "rate", Type: TypeInt, Default: 60, Min: ptr(1), Max: ptr(3600), Unit: "runs an hour",
		Description: "At most this many runs in any hour; an event past it is dropped. One due to run more " +
			"than three times its rate in an hour (its action triggering it, say) is paused.",
	},
}

var RunFields = []Field{
	{
		Name: "timeout", Type: TypeDuration, Default: "20m",
		Description: "How long a run may take before it's stopped and recorded as failed.",
	},
	eachRunField,
	catchUpWindowField,
}

var PromptFields = []Field{
	{
		Name: "effort", Type: TypeEnum, Default: "default",
		Enum: []string{"default", "none", "low", "medium", "high", "xhigh", "max"},
		Description: "How hard the model thinks; default leaves it to the model backend. none turns thinking off " +
			"(on an OpenAI-compatible API only); there, the api backend takes none, low, medium or high, sent as reasoning_effort.",
	},
	{
		Name: "folder", Type: TypePath,
		Description: "Folder the run works in (agent CLI backends), with its project instructions added to the prompt's " +
			"(CLAUDE.md on claude-code, AGENTS.md on codex). " +
			"Without one, runs work in an empty temporary folder, or, with session save, in an empty folder of its " +
			"own that's kept.",
	},
	{
		Name: "session", Type: TypeEnum, Default: "discard", Enum: []string{"discard", "save"},
		Description: "save keeps the agent CLI session and records its ID, folder and backend with the run, so it can " +
			"be resumed from that folder with that backend's CLI (its folder, or one of its own when it has " +
			"none); discard leaves nothing behind.",
	},
	{
		Name: "concurrency", Type: TypeEnum, Default: "queue", Enum: []string{"queue", "parallel"},
		Description: "queue waits for other queued runs (one at a time on this device, whichever goes stale soonest first); " +
			"parallel runs alongside them. Runs of one prompt never overlap either way.",
	},
	{
		Name: "builtinTools", Type: TypeList, Default: []string{},
		Description: "Agent CLI built-in tools the run may use, allowed explicitly, in the backend's own names: " +
			"claude-code's tools (e.g. Read, Grep, Bash, Edit); on codex shell, write (the sandbox may write in the " +
			"run's folder), network (with write), web_search, view_image. Dry runs get only those that can't change anything.",
	},
}

func FieldNames(tables ...[]Field) []string {
	var names []string
	for _, t := range tables {
		for _, f := range t {
			if !slices.Contains(names, f.Name) {
				names = append(names, f.Name)
			}
		}
	}
	return names
}

func StreamSettings(prefix string) []Setting {
	return []Setting{{Key: prefix + "enabled", Type: TypeBool, Default: true,
		Description: "Whether the stream runs (while something that's on listens to it)."}}
}

func FieldSettings(prefix string, fileValues map[string]any, tables ...[]Field) []Setting {
	var out []Setting
	for _, t := range tables {
		for _, f := range t {
			st := Setting{
				Key: prefix + f.Name, Type: f.Type, Default: f.Default,
				Description: f.Description, Unit: f.Unit, Enum: f.Enum, Min: f.Min, Max: f.Max,
			}
			if v, ok := fileValues[f.Name]; ok {
				st.Default = v
				if n, err := st.Normalize(v); err == nil {
					st.Default = n
				}
			}
			out = append(out, st)
		}
	}
	return out
}

func Lookup(key string) (Setting, bool) { return lookupIn(Registry, key) }

func lookupIn(list []Setting, key string) (Setting, bool) {
	for _, s := range list {
		if s.Key == key {
			return s, true
		}
	}
	return Setting{}, false
}

func (s Setting) Parse(input string) (any, error) {
	in := strings.TrimSpace(input)
	switch s.Type {
	case TypeBool:
		v, err := strconv.ParseBool(in)
		if err != nil {
			return nil, fmt.Errorf("%s: want true or false", s.Key)
		}
		return v, nil
	case TypeInt:
		v, err := strconv.Atoi(in)
		if err != nil {
			return nil, fmt.Errorf("%s: want a whole number", s.Key)
		}
		return v, s.checkRange(float64(v))
	case TypeNumber, TypePercent:
		if s.Type == TypePercent {
			in = strings.TrimSuffix(in, "%")
		}
		v, err := strconv.ParseFloat(in, 64)
		if err != nil {
			return nil, fmt.Errorf("%s: want a number", s.Key)
		}
		return v, s.checkRange(v)
	case TypeDuration:
		d, err := ParseDuration(in)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("%s: want a positive duration like 15m, 72h or 14d", s.Key)
		}
		return in, nil
	case TypeCron:
		if err := checkCron(in); err != nil {
			return nil, fmt.Errorf("%s: %w", s.Key, err)
		}
		return in, nil
	case TypeEnum:
		for _, e := range s.Enum {
			if in == e {
				return in, nil
			}
		}
		return nil, fmt.Errorf("%s: want one of %s", s.Key, strings.Join(s.Enum, ", "))
	case TypeString:
		return in, nil
	case TypePath:
		if in == "" {
			return nil, fmt.Errorf("%s: want a path", s.Key)
		}
		return in, nil
	case TypeList:
		var items []string
		for _, item := range strings.Split(in, ",") {
			if item = strings.TrimSpace(item); item != "" {
				items = append(items, item)
			}
		}
		return s.checkItems(items)
	}
	return nil, fmt.Errorf("%s: unsupported type %s", s.Key, s.Type)
}

func (s Setting) checkItems(items []string) ([]string, error) {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if len(s.Enum) > 0 && !slices.Contains(s.Enum, item) {
			return nil, fmt.Errorf("%s: %q isn't one of %s", s.Key, item, strings.Join(s.Enum, ", "))
		}
		out = append(out, item)
	}
	return out, nil
}

func (s Setting) Normalize(v any) (any, error) {
	if s.Type == TypeList {
		switch list := v.(type) {
		case []string:
			return s.checkItems(list)
		case []any:
			items := make([]string, 0, len(list))
			for _, item := range list {
				str, ok := item.(string)
				if !ok {
					return nil, fmt.Errorf("%s: list items must be text, got %v", s.Key, item)
				}
				items = append(items, str)
			}
			return s.checkItems(items)
		}
	}
	return s.Parse(fmt.Sprint(v))
}

func ExpandPath(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, strings.TrimPrefix(p, "~")), nil
	}
	return p, nil
}

func (s Setting) checkRange(v float64) error {
	if s.Min != nil && v < *s.Min {
		return fmt.Errorf("%s: must be at least %g", s.Key, *s.Min)
	}
	if s.Max != nil && v > *s.Max {
		return fmt.Errorf("%s: must be at most %g", s.Key, *s.Max)
	}
	return nil
}

func checkCron(expr string) error {
	if len(strings.Fields(expr)) != 5 {
		return fmt.Errorf("want a 5-field cron expression (minute hour day month weekday), got %q", expr)
	}
	if err := occurrence.Schedule(expr).Check(); err != nil {
		return fmt.Errorf("invalid cron expression %q: %w", expr, err)
	}
	return nil
}

func (s Setting) Text(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case []string:
		return strings.Join(v, ",")
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}
