// Package settings is the single source of truth for user settings: every setting
// is declared once in Registry (key, type, default, constraints, description).
// The settings CLI, validation, the generated contract (contracts/settings.schema.json)
// and future settings UIs are all derived from it. Adding a setting = adding an entry.
package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/robfig/cron/v3"
)

// Type is a setting's value type.
type Type string

// Setting types.
const (
	TypeBool     Type = "bool"
	TypeInt      Type = "int"
	TypeNumber   Type = "number"
	TypePercent  Type = "percent"  // 0–100; accepts "50" or "50%"
	TypeDuration Type = "duration" // Go duration, or whole days first, e.g. "15m", "72h", "14d"
	TypeCron     Type = "cron"     // 5-field cron expression, local time
	TypeEnum     Type = "enum"
	TypeString   Type = "string"
	TypePath     Type = "path" // a file or folder; "~/" is the home folder
	TypeList     Type = "list" // a list of strings; on the CLI comma-separated ("a,b"); Enum, if set, limits the items
)

// Types are every setting type.
var Types = []Type{TypeBool, TypeInt, TypeNumber, TypePercent, TypeDuration, TypeCron, TypeEnum, TypeString, TypePath, TypeList}

// Valid reports whether t is a known type.
func (t Type) Valid() bool { return slices.Contains(Types, t) }

// Setting declares one setting.
type Setting struct {
	Key         string   `json:"key"`
	Type        Type     `json:"type"`
	Default     any      `json:"default"`
	Description string   `json:"description"`
	Unit        string   `json:"unit,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	// EnumHelp says in a line what each enum value means, for choosing one:
	// setup lists them, the Settings window shows the selected one's.
	EnumHelp map[string]string `json:"enumHelp,omitempty"`
	// FormerValues are former enum values still taken, each read as the value it became.
	FormerValues map[string]Former `json:"-"`
	Min          *float64          `json:"min,omitempty"`
	Max          *float64          `json:"max,omitempty"`
	// NotImplemented marks a setting declared ahead of the feature that uses it:
	// it can be set, but has no effect yet.
	NotImplemented bool `json:"notImplemented,omitempty"`
	// Backend is the llm.backend it applies to; empty: every backend.
	Backend string `json:"backend,omitempty"`
}

// Former is a former enum value: the value it became, the settings it retires, and those it meant while unset.
type Former struct {
	To      string
	Retired map[string]string
	Implies map[string]string
}

// OllamaURL is Ollama's API on this machine.
const OllamaURL = "http://localhost:11434/v1"

func ptr(f float64) *float64 { return &f }

// Registry lists every setting. Keys are dotted, lowercase, kebab-case segments.
var Registry = []Setting{
	{
		Key: "llm.backend", Type: TypeEnum, Default: "api", Enum: []string{"claude-code", "api", "codex", "none"},
		Description: "What runs your routines.",
		EnumHelp: map[string]string{
			"claude-code": "Claude Code on your Claude subscription (recommended)",
			"api":         "A model API with your key: Anthropic's, paid per token, or any OpenAI-compatible server, hosted or your own (llm.api.url)",
			"codex":       "OpenAI's Codex CLI (experimental, untested)",
			"none":        "No model: only programs, program hooks and watchers run",
		},
		FormerValues: map[string]Former{
			"claude-api": {To: "api"},
			"local": {To: "api", Implies: map[string]string{"llm.api.url": OllamaURL}, Retired: map[string]string{
				"llm.local.url": "llm.api.url", "llm.openai-compat.base-url": "llm.api.url",
				"llm.local.model": "llm.api.model", "llm.local.keep-alive": "llm.api.keep-alive",
			}},
		},
	},
	{
		Key: "llm.api.url", Type: TypeString, Default: "https://api.anthropic.com", Backend: "api",
		Description: "The model API the api backend runs routines on. Anthropic's API (the default) speaks its own protocol " +
			"and its runs count toward the llm.budget.* budgets at list prices; any other URL speaks the OpenAI-compatible " +
			"one: OpenAI's (https://api.openai.com/v1), DeepSeek, Kimi, or your own server such as Ollama " +
			"(http://localhost:11434/v1), llama.cpp's llama-server, vLLM or LM Studio (experimental, untested); those runs " +
			"have no list price. Its key: `auth login api` (Ollama needs none).",
	},
	{
		Key: "llm.api.model", Type: TypeString, Default: "", Backend: "api",
		Description: "The model routines run on with the api backend: its name on llm.api.url (e.g. claude-sonnet-5-5, " +
			"gpt-5.5, qwen3:8b). It replaces the model a routine names, unless that's one named for llm.api.url's protocol " +
			"(anthropic/<model> on Anthropic's API; openai/<model> on any other, so a model whose name has a slash is " +
			"written openai/org/model, e.g. openai/hf.co/org/model). Empty: each routine's own.",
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
		Description: "Length of the rolling short budget window (runs on Anthropic's API).",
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
		Description: "How long run history and logs are kept.",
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
		Description: "Notify me when a routine, hook or watcher turns red, once until it's well again (clicking one opens " +
			"what it's about: the run, if it's about one).",
	},
	{
		Key: "plugins.open-apps", Type: TypeBool, Default: true,
		Description: "Keep open the apps plugins need (iMCP, say): the scheduler opens one in the background when it isn't " +
			"running and a routine or hook that's on uses its plugin. Off, setup says when one isn't running; a run " +
			"still opens it before connecting to its plugin.",
	},
	{
		Key: "update.auto", Type: TypeBool, Default: true,
		Description: "Install new releases by themselves, as soon as no routine or hook is running (the scheduler checks " +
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
		Description: "How much each memories file may hold (every routine's, and each routine's own): " +
			"what a run's prompt gets, kept small. Past it, `memory add` asks to compact first.",
	},
}

// Retired are settings that are no more: renamed (to their new key) or
// removed (""). A config file an older version wrote reads as if it used the
// new keys, and the next change to the settings rewrites them so.
var Retired = map[string]string{
	"notifications.failures": "runs.failure-notifications",
	// Clicking a notification always shows its run.
	"notifications.on-click": "",
	// The local backend's, moved to llm.api.* only under llm.backend local.
	"llm.openai-compat.base-url": "",
	"llm.local.url":              "",
	"llm.local.model":            "",
	"llm.local.keep-alive":       "",
}

// each-run's values.
const (
	EachRunSupersedes  = "supersedes-previous"
	EachRunStandsAlone = "stands-alone"
)

// RoutineField is a per-routine setting. A routine file sets it in its
// frontmatter as automator.<Name>; settings override it per routine as
// routines.<routine>.<Name>. Declaring a field here is all it takes: routine
// parsing, validation, `settings`, the settings schema and future settings UIs
// all derive from this list.
type RoutineField struct {
	Name        string
	Type        Type
	Default     any // when the routine file doesn't set it; nil = the file must
	Description string
	Unit        string
	Enum        []string
	Min, Max    *float64
	// ScheduledOnly fields exist only for routines with a schedule.
	ScheduledOnly bool
}

// RoutineFields are every per-routine setting.
var RoutineFields = []RoutineField{
	{
		Name: "enabled", Type: TypeBool, Default: true,
		Description: "Whether the routine runs on its schedule.",
	},
	{
		Name: "schedule", Type: TypeCron, ScheduledOnly: true,
		Description: "When the routine runs (cron, local time). A routine without one runs only by hand.",
	},
	{
		Name: "staleness", Type: TypeDuration, Default: "1h", ScheduledOnly: true,
		Description: "How late a missed run may still run before it's recorded as missed.",
	},
	{
		Name: "timeout", Type: TypeDuration, Default: "20m",
		Description: "How long a run may take before it's stopped and recorded as failed.",
	},
	{
		Name: "each-run", Type: TypeEnum, Default: EachRunSupersedes, Enum: []string{EachRunSupersedes, EachRunStandsAlone},
		Description: "supersedes-previous: a run that works makes the earlier ones that didn't irrelevant (its health is its " +
			"last run's). stands-alone: each run's result is its own, so every occurrence missed or failed within its " +
			"catch-up-window is a gap, recorded one by one, until a run of it succeeds or it's dismissed.",
	},
	{
		Name: "catch-up-window", Type: TypeDuration, Default: "14d",
		Description: "How far back an occurrence can be a gap (each-run stands-alone); older ones stay in its history.",
	},
	{
		Name: "effort", Type: TypeEnum, Default: "default",
		Enum: []string{"default", "none", "low", "medium", "high", "xhigh", "max"},
		Description: "How hard the model thinks; default leaves it to the model backend. none turns thinking off " +
			"(on an OpenAI-compatible API only); there, the api backend takes none, low, medium or high, sent as reasoning_effort.",
	},
	{
		Name: "folder", Type: TypePath,
		Description: "Folder the run works in (agent CLI backends), with its project instructions added to the routine's " +
			"(CLAUDE.md on claude-code, AGENTS.md on codex). " +
			"Without one, runs work in an empty temporary folder, or, with session save, in an empty folder of the " +
			"routine's own that's kept.",
	},
	{
		Name: "session", Type: TypeEnum, Default: "discard", Enum: []string{"discard", "save"},
		Description: "save keeps the agent CLI session and records its ID, folder and backend with the run, so it can " +
			"be resumed from that folder with that backend's CLI (the routine's folder, or one of its own when it has " +
			"none); discard leaves nothing behind.",
	},
	{
		Name: "concurrency", Type: TypeEnum, Default: "queue", Enum: []string{"queue", "parallel"},
		Description: "queue waits for other queued runs (one at a time on this device, tightest staleness first); " +
			"parallel runs alongside them. A routine never overlaps itself either way.",
	},
	{
		Name: "builtinTools", Type: TypeList, Default: []string{},
		Description: "Agent CLI built-in tools the run may use, allowed explicitly, in the backend's own names: " +
			"claude-code's tools (e.g. Read, Grep, Bash, Edit); on codex shell, write (the sandbox may write in the " +
			"run's folder), network (with write), web_search, view_image. Dry runs get only those that can't change anything.",
	},
}

// RoutineFieldNames are the automator.* names routine files may use for settings.
func RoutineFieldNames() []string {
	names := make([]string, len(RoutineFields))
	for i, f := range RoutineFields {
		names[i] = f.Name
	}
	return names
}

// ProgramFields are the per-routine settings a program has: when it runs, and
// for how long. The others are an LLM routine's.
var ProgramFields = []string{"enabled", "schedule", "staleness", "timeout", "each-run", "catch-up-window"}

// HookFields are a hook's own settings, besides what its action takes
// (HookActionFields): hooks.<hook>.<Name>, set in its file as automator.<Name>
// (a prompt's) or <Name> (a hook.yaml's).
var HookFields = []RoutineField{
	{
		Name: "enabled", Type: TypeBool, Default: true,
		Description: "Whether the hook runs when its events come.",
	},
	{
		Name: "staleness", Type: TypeDuration, Default: "10m",
		Description: "How old an event may be when the hook would run (its at time); an older one is dropped, " +
			"e.g. one that happened while the computer slept.",
	},
	{
		Name: "timeout", Type: TypeDuration, Default: "20m",
		Description: "How long a run may take before it's stopped and recorded as failed.",
	},
	{
		Name: "each-run", Type: TypeEnum, Default: EachRunSupersedes, Enum: []string{EachRunSupersedes, EachRunStandsAlone},
		Description: "supersedes-previous: a run that works makes the earlier ones that didn't irrelevant (its health is its " +
			"last run's). stands-alone: each run's result is its own, so every occurrence missed or failed within its " +
			"catch-up-window is a gap, recorded one by one, until a run of it succeeds or it's dismissed.",
	},
	{
		Name: "catch-up-window", Type: TypeDuration, Default: "14d",
		Description: "How far back an occurrence can be a gap (each-run stands-alone); older ones stay in its history.",
	},
	{
		Name: "rate", Type: TypeInt, Default: 60, Min: ptr(1), Max: ptr(3600), Unit: "runs an hour",
		Description: "At most this many runs in any hour; an event past it is dropped. A hook due to run more " +
			"than three times its rate in an hour (its action triggering it, say) is paused.",
	},
}

// HookActionFields are the LLM routine settings an LLM hook's prompt takes
// too (a program hook takes none).
var HookActionFields = []string{"effort", "folder", "session", "concurrency", "builtinTools"}

// HookFieldNames are the setting names a hook's file may use: an LLM hook's
// (llm) or a program hook's.
func HookFieldNames(llm bool) []string {
	var names []string
	for _, f := range HookFields {
		names = append(names, f.Name)
	}
	if llm {
		names = append(names, HookActionFields...)
	}
	return names
}

// HookSettings are a hook's settings (hooks.<hook>.<field>), with defaults
// from its file: its own, then (llm) its action's.
func HookSettings(hook string, fileValues map[string]any, llm bool) []Setting {
	out := scopedSettings("hooks", hook, fileValues, HookFields, nil)
	if llm {
		out = append(out, scopedSettings("hooks", hook, fileValues, RoutineFields, HookActionFields)...)
	}
	return out
}

// WatcherSettings are a watcher's settings: watchers.<watcher>.enabled.
func WatcherSettings(watcher string) []Setting {
	return []Setting{{Key: "watchers." + watcher + ".enabled", Type: TypeBool, Default: true,
		Description: "Whether the watcher runs (while a hook that's on listens to it)."}}
}

// RoutineSettings are the settings of one routine, with defaults taken from the
// automator.* values in its file (fileValues; missing ones fall back to the
// field's default). A routine without a schedule gets no scheduled-only fields.
func RoutineSettings(routine string, fileValues map[string]any) []Setting {
	return RoutineSettingsOf(routine, fileValues, nil)
}

// RoutineSettingsOf is RoutineSettings with only the fields named (every
// field when names is nil): a program's are ProgramFields.
func RoutineSettingsOf(routine string, fileValues map[string]any, names []string) []Setting {
	_, scheduled := fileValues["schedule"]
	var fields []RoutineField
	for _, f := range RoutineFields {
		if !f.ScheduledOnly || scheduled {
			fields = append(fields, f)
		}
	}
	return scopedSettings("routines", routine, fileValues, fields, names)
}

// scopedSettings are fields (only those named, when names isn't nil) as
// <scope>.<name>.<field> settings, with defaults from fileValues.
func scopedSettings(scope, name string, fileValues map[string]any, fields []RoutineField, names []string) []Setting {
	var out []Setting
	for _, f := range fields {
		if names != nil && !slices.Contains(names, f.Name) {
			continue
		}
		st := Setting{
			Key: scope + "." + name + "." + f.Name, Type: f.Type, Default: f.Default,
			Description: f.Description, Unit: f.Unit, Enum: f.Enum, Min: f.Min, Max: f.Max,
		}
		// The file's value is the routine's default, in canonical form (a YAML
		// list arrives as []any). Routine parsing has already validated it.
		if v, ok := fileValues[f.Name]; ok {
			st.Default = v
			if n, err := st.Normalize(v); err == nil {
				st.Default = n
			}
		}
		out = append(out, st)
	}
	return out
}

// Lookup finds a setting by key in the static registry.
func Lookup(key string) (Setting, bool) { return lookupIn(Registry, key) }

func lookupIn(list []Setting, key string) (Setting, bool) {
	for _, s := range list {
		if s.Key == key {
			return s, true
		}
	}
	return Setting{}, false
}

// Parse converts user input (as typed on the CLI) to the setting's canonical value,
// validating it. Canonical values: bool, int, float64 (number/percent), string otherwise.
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
		in = s.Canonical(in)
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

// Canonical is an enum value as the setting takes it now: a former value is the one it became; any other is
// returned as it is.
func (s Setting) Canonical(v string) string {
	if f, ok := s.FormerValues[v]; ok {
		return f.To
	}
	return v
}

// checkItems validates a list's items against Enum (when set).
func (s Setting) checkItems(items []string) ([]string, error) {
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = s.Canonical(item)
		if len(s.Enum) > 0 && !slices.Contains(s.Enum, item) {
			return nil, fmt.Errorf("%s: %q isn't one of %s", s.Key, item, strings.Join(s.Enum, ", "))
		}
		out = append(out, item)
	}
	return out, nil
}

// Normalize converts a value read from the config file (YAML-decoded) to canonical
// form, validating it, by round-tripping through Parse.
func (s Setting) Normalize(v any) (any, error) {
	if s.Type == TypeList {
		switch list := v.(type) {
		case []string:
			return s.checkItems(list)
		case []any: // as decoded from YAML or JSON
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

// ExpandPath resolves a path setting's value: "~/" is the home folder.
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

// checkCron does a structural check of a 5-field cron expression. The scheduler
// performs full parsing; this catches typos at `settings set` time.
func checkCron(expr string) error {
	if len(strings.Fields(expr)) != 5 {
		return fmt.Errorf("want a 5-field cron expression (minute hour day month weekday), got %q", expr)
	}
	if _, err := cron.ParseStandard(expr); err != nil {
		return fmt.Errorf("invalid cron expression %q: %w", expr, err)
	}
	return nil
}

// Text writes a value the way Parse takes it: lists comma-separated, nothing
// for an unset value.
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
