package prompts

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/names"

	"github.com/google/dotprompt/go/dotprompt"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

const (
	Ext             = ".prompt"
	Namespace       = "autonomator"
	PartialPrefix   = "_"
	MemoriesPartial = "memories"
)

type Prompt struct {
	Servers   []string
	Tools     []string
	Fixed     llm.Fixed
	Model     string
	Params    []Param
	Platforms []string
	Backends  []string
	Outcome   llm.Contract
	Output    bool
}

type Definition struct {
	installation.File
	Prompt
	Values           map[string]any
	Version, Changes string
}

var TriggerKeys = []string{"on", "expect", "batch"}

type Field struct {
	Name        string
	Written     string
	Type        string
	Description string
}

const ReliesOnKey = "relies-on"

const ReliesOnMeans = "The other prompts and programs it relies on, by name. While one of them is red, paused or not installed, " +
	"it's red too and doesn't run, by hand or otherwise, until they're all well. Trusting it trusts them too, and doesn't turn them on."

var Fields = []Field{
	{Name: "servers", Type: "list", Description: "The plugins its tools come from, the MCP servers added with `plugins add`. " +
		"Needed for every tool it lists but the app's own."},
	{Name: "fixed", Type: "plugin: argument: value", Description: "Values it gives its plugins that the model can't change " +
		"(`{cogsworth: {project: acme}}`): each is an argument that every tool of that plugin it lists takes. The model isn't " +
		"offered it, the app sends it with every call, and a call that gives another is refused. Part of what's trusted. A " +
		"prompt that has any can't have built-in tools that reach files or commands."},
	{Name: "parameters", Type: "list of parameters", Description: "Values that differ per person or project, each a " +
		"setting of its own (its params.<name>); see Parameters."},
	{Name: ReliesOnKey, Type: "list", Description: ReliesOnMeans},
	{Name: "platforms", Type: "list", Description: "The platforms it runs on (" + strings.Join(Platforms, ", ") + "); left out, all."},
	{Name: "backends", Type: "list", Description: "The llm.backend values it works with; left out, all. A template " +
		"that doesn't list the selected backend won't install."},
	{Name: "version", Type: "text", Description: "A template's version, shown beside it and what was installed from it " +
		"(e.g. \"1.2.0\"); whether a template changed is told by its content, not this."},
	{Name: "changes", Type: "text", Description: "A template's note of what changed in this version, shown when it's " +
		"offered as an update."},
	{Name: "outcome", Type: "section", Description: "Its outcome contract (see How a run ends): `done`, what success means; " +
		"`nothingToDo`, the only cases of nothing to do (none: it can't report nothing_to_do); `writes`, tools of its " +
		"`tools` done needs a successful call of."},
}

var OutcomeKeys = []string{"done", "nothingToDo", "writes"}

type Param struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Default     any      `json:"default,omitempty"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Required    bool     "json:\"required\" desc:\"Required is true for a parameter without a default; DefaultText is the\\ndefault written as `templates install --set` takes it. Both are worked\\nout when the prompt is parsed.\""
	DefaultText string   `json:"defaultText,omitempty"`
}

type paramInput struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Default     any      `json:"default,omitempty"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
}

func (p Param) Setting(prefix string) settings.Setting {
	return settings.Setting{
		Key: prefix + "params." + p.Name, Type: settings.Type(p.Type),
		Default: p.Default, Description: p.Description, Enum: p.Enum,
	}
}

var Platforms = []string{"macos", "linux", "windows"}

func Platform() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}

func (r Prompt) RunsHere() bool {
	return len(r.Platforms) == 0 || slices.Contains(r.Platforms, Platform())
}

func (r Prompt) Supports(backend string) bool {
	return backend != llm.NoBackend && (len(r.Backends) == 0 || slices.Contains(r.Backends, backend))
}

func (r Prompt) UsesTools() bool { return len(r.Tools) > 0 || len(r.Fixed) > 0 }

type Set struct {
	Prompts  []Definition
	Partials map[string]string
	Broken   []installation.Broken
}

func Load(dir string) (*Set, error) {
	set := &Set{Partials: map[string]string{}}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return set, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		file := e.Name()
		if e.IsDir() || strings.HasPrefix(file, ".") || !strings.HasSuffix(file, Ext) {
			continue
		}
		path := filepath.Join(dir, file)
		stem := strings.TrimSuffix(file, Ext)
		fail := func(err error) {
			set.Broken = append(set.Broken, installation.Broken{Name: stem, Path: path, Why: said.TextOf(err)})
		}

		if name, ok := strings.CutPrefix(stem, PartialPrefix); ok {
			src, err := loadPartial(path, name)
			if err != nil {
				fail(err)
				continue
			}
			set.Partials[name] = src
			continue
		}
		r, err := parse(path, stem)
		if err != nil {
			fail(err)
			continue
		}
		set.Prompts = append(set.Prompts, r)
	}
	sort.Slice(set.Prompts, func(i, j int) bool { return set.Prompts[i].Name() < set.Prompts[j].Name() })
	return set, nil
}

func loadPartial(path, name string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return Partial(name, b)
}

func Partial(name string, raw []byte) (string, error) {
	if !names.Valid(name) {
		return "", errors.New("partial names are lowercase letters, digits and dashes")
	}
	if name == MemoriesPartial {
		return "", fmt.Errorf("the %q partial is provided by the app", MemoriesPartial)
	}
	return string(raw), nil
}

func parse(path, name string) (Definition, error) {
	if !names.Valid(name) {
		return Definition{}, said.Errorf("%s names are lowercase letters, digits and dashes (variants like name.variant.prompt aren't supported)", said.NounOf(""))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Definition{}, err
	}
	return parseSource(path, name, raw)
}

func parseSource(path, name string, raw []byte) (Definition, error) {
	if err := checkFrontmatter(raw); err != nil {
		return Definition{}, err
	}
	doc, err := dotprompt.ParseDocument(string(raw))
	if err != nil {
		return Definition{}, err
	}
	if _, nested := doc.Raw[Namespace]; nested {
		return Definition{}, fmt.Errorf("write %s fields as dotted keys (%s.servers: [...]), not a nested %s: block", Namespace, Namespace, Namespace)
	}
	ext := doc.Ext[Namespace]
	var outcome map[string]any
	var fixed any
	for ns, entries := range doc.Ext {
		switch {
		case ns == Namespace:
		case ns == Namespace+".outcome":
			outcome = map[string]any{}
			for field, v := range entries {
				outcome[field] = v
			}
		case ns == Namespace+".fixed":
			byPlugin := map[string]any{}
			for plugin, v := range entries {
				byPlugin[plugin] = v
			}
			fixed = byPlugin
		case ns == Namespace+".on" || ns == Namespace+".expect":
			key := strings.TrimPrefix(ns, Namespace+".")
			section := map[string]any{}
			for field, v := range entries {
				section[field] = v
			}
			if _, dup := ext[key]; dup {
				return Definition{}, fmt.Errorf("%s is written twice", ns)
			}
			if ext == nil {
				ext = map[string]any{}
			}
			ext[key] = section
		case strings.HasPrefix(ns, Namespace+"."):
			for field := range entries {
				return Definition{}, fmt.Errorf("%s.* fields: unknown field %q", Namespace, strings.TrimPrefix(ns, Namespace+".")+"."+field)
			}
		}
	}
	fields := map[string]bool{}
	for _, f := range Fields {
		fields[f.Name] = true
	}
	for _, n := range settings.FieldNames(settings.ScheduleFields, settings.EventFields, settings.RunFields, settings.PromptFields) {
		fields[n] = true
	}
	for _, n := range TriggerKeys {
		fields[n] = true
	}
	values := map[string]any{}
	var servers, platforms, backends []string
	var version, changes string
	var params []Param
	for k, v := range ext {
		switch {
		case k == "version" || k == "changes":
			text, ok := v.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return Definition{}, fmt.Errorf("%s.%s: want text (quote a version: \"1.2.0\")", Namespace, k)
			}
			if k == "version" {
				version = strings.TrimSpace(text)
			} else {
				changes = strings.TrimSpace(text)
			}
		case k == "servers":
			if err := decodeStrict(map[string]any{"servers": v}, &struct {
				Servers *[]string `json:"servers"`
			}{&servers}); err != nil {
				return Definition{}, fmt.Errorf("%s.servers: %w", Namespace, err)
			}
		case k == "parameters":
			var written []paramInput
			if err := decodeStrict(map[string]any{"p": v}, &struct {
				P *[]paramInput `json:"p"`
			}{&written}); err != nil {
				return Definition{}, fmt.Errorf("%s.parameters: %w", Namespace, err)
			}
			for _, in := range written {
				params = append(params, Param{Name: in.Name, Type: in.Type, Default: in.Default, Description: in.Description, Enum: in.Enum})
			}
		case k == "outcome":
			m, ok := v.(map[string]any)
			if !ok {
				return Definition{}, fmt.Errorf("%s.outcome: want a section (done, nothingToDo, writes)", Namespace)
			}
			if outcome != nil {
				return Definition{}, fmt.Errorf("%s.outcome is written twice", Namespace)
			}
			outcome = m
		case k == "fixed":
			if fixed != nil {
				return Definition{}, fmt.Errorf("%s.fixed is written twice", Namespace)
			}
			fixed = cmp.Or(v, any(""))
		case k == "platforms":
			if err := decodeStrict(map[string]any{"p": v}, &struct {
				P *[]string `json:"p"`
			}{&platforms}); err != nil {
				return Definition{}, fmt.Errorf("%s.platforms: %w", Namespace, err)
			}
		case k == "backends":
			if err := decodeStrict(map[string]any{"b": v}, &struct {
				B *[]string `json:"b"`
			}{&backends}); err != nil {
				return Definition{}, fmt.Errorf("%s.backends: %w", Namespace, err)
			}
		case k == "permissions":
			return Definition{}, fmt.Errorf("a prompt has no %s.permissions: it needs what the plugins in %s.servers declare (in their plugin.yaml), shown when it's reviewed", Namespace, Namespace)
		case fields[k]:
			values[k] = v
		default:
			return Definition{}, fmt.Errorf("%s.* fields: unknown field %q", Namespace, k)
		}
	}
	if err := llm.CheckToolNames(servers, doc.Tools); err != nil {
		return Definition{}, fmt.Errorf("tools: %w", err)
	}
	var held llm.Fixed
	if fixed != nil {
		if held, err = llm.ParseFixed(fixed, servers); err != nil {
			return Definition{}, fmt.Errorf("%s.fixed: %w", Namespace, err)
		}
	}
	contract, err := parseOutcome(outcome, doc.Tools)
	if err != nil {
		return Definition{}, err
	}
	r := Prompt{Servers: servers, Tools: doc.Tools, Fixed: held, Model: doc.Model, Params: params, Platforms: platforms, Backends: backends, Outcome: contract, Output: doc.Raw["output"] != nil}
	if _, err := CheckParams(params); err != nil {
		return Definition{}, err
	}
	for _, p := range platforms {
		if !slices.Contains(Platforms, p) {
			return Definition{}, fmt.Errorf("%s.platforms: unknown platform %q (want %s)", Namespace, p, strings.Join(Platforms, " or "))
		}
	}
	if def, ok := settings.Lookup("llm.backend"); ok {
		var named []string
		for _, b := range backends {
			if !slices.Contains(def.Enum, b) {
				return Definition{}, fmt.Errorf("%s.backends: unknown backend %q (want %s)", Namespace, b, strings.Join(def.Enum, " or "))
			}
			if !slices.Contains(named, b) {
				named = append(named, b)
			}
		}
		r.Backends = named
	}
	return Definition{File: installation.NewFile(name, path, doc.Description, string(raw)), Prompt: r, Values: values, Version: version, Changes: changes}, nil
}

func parseOutcome(m map[string]any, tools []string) (llm.Contract, error) {
	var c llm.Contract
	if m == nil {
		return c, nil
	}
	var in struct {
		Done        string    `json:"done"`
		NothingToDo *[]string `json:"nothingToDo"`
		Writes      []string  `json:"writes"`
	}
	if err := decodeStrict(m, &in); err != nil {
		return c, fmt.Errorf("%s.outcome: %w (its keys: %s)", Namespace, err, strings.Join(OutcomeKeys, ", "))
	}
	c.Done, c.Writes = strings.TrimSpace(in.Done), in.Writes
	if c.Done == "" {
		return c, fmt.Errorf("%s.outcome.done: say what success means, in a sentence", Namespace)
	}
	if in.NothingToDo == nil {
		return c, fmt.Errorf("%s.outcome.nothingToDo: list the only cases in which there's nothing to do ([] for none)", Namespace)
	}
	seen := map[string]bool{}
	for _, k := range *in.NothingToDo {
		k = strings.TrimSpace(k)
		switch {
		case k == "":
			return c, fmt.Errorf("%s.outcome.nothingToDo: a case is empty", Namespace)
		case seen[k]:
			return c, fmt.Errorf("%s.outcome.nothingToDo: %q is listed twice", Namespace, k)
		}
		seen[k] = true
		c.NothingToDo = append(c.NothingToDo, k)
	}
	for _, w := range c.Writes {
		if !slices.Contains(tools, w) {
			return c, fmt.Errorf("%s.outcome.writes: %q isn't one of its tools", Namespace, w)
		}
	}
	return c, nil
}

var ErrNoOutcome = errors.New("it declares no " + Namespace + ".outcome: say what done means (" + Namespace +
	".outcome.done) and the only cases of nothing to do (" + Namespace + ".outcome.nothingToDo, [] for none)")

func RequireOutcome(r Prompt) error {
	if r.Outcome.Declared() {
		return nil
	}
	return ErrNoOutcome
}

var inputNames = map[string]bool{"today": true, "since": true, "now": true, "trigger": true}

func CheckParams(params []Param) ([]Param, error) {
	if err := checkParams(params); err != nil {
		return nil, err
	}
	for i, p := range params {
		params[i].Required = p.Default == nil
		if p.Default != nil {
			params[i].DefaultText = p.Setting("").Text(p.Default)
		}
	}
	return params, nil
}

func checkParams(params []Param) error {
	seen := map[string]bool{}
	for _, p := range params {
		switch {
		case !paramRE.MatchString(p.Name):
			return fmt.Errorf("%s.parameters: %q: names are lowercase letters, digits and underscores, starting with a letter", Namespace, p.Name)
		case inputNames[p.Name]:
			return fmt.Errorf("%s.parameters: %q is a built-in input", Namespace, p.Name)
		case seen[p.Name]:
			return fmt.Errorf("%s.parameters: %q declared twice", Namespace, p.Name)
		}
		seen[p.Name] = true
		def := p.Setting("")
		if !def.Type.Valid() {
			return fmt.Errorf("%s.parameters: %q: unknown type %q", Namespace, p.Name, p.Type)
		}
		if p.Type == string(settings.TypeEnum) && len(p.Enum) == 0 {
			return fmt.Errorf("%s.parameters: %q: an enum needs its values (enum: [...])", Namespace, p.Name)
		}
		if p.Default != nil {
			if _, err := def.Normalize(p.Default); err != nil {
				return fmt.Errorf("%s.parameters: %q: default: %w", Namespace, p.Name, err)
			}
		}
	}
	return nil
}

var paramRE = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func decodeStrict(m map[string]any, v any) error {
	if len(m) == 0 {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func Inputs(o occurrence.Actual) map[string]any {
	at := o.At()
	return map[string]any{
		"today":   at.Format("Monday 2006-01-02"),
		"since":   PreviousWorkday(at).Format("Monday 2006-01-02"),
		"now":     at.Format(time.RFC3339),
		"trigger": o.Input(),
	}
}

func PreviousWorkday(now time.Time) time.Time {
	d := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for {
		d = d.AddDate(0, 0, -1)
		if wd := d.Weekday(); wd != time.Saturday && wd != time.Sunday {
			return d
		}
	}
}

var partialRE = regexp.MustCompile(`\{\{~?#?>\s*(?:"([^"]+)"|'([^']+)'|([^\s}"'(]*))`)

func PartialsIn(source string) (names []string, dynamic bool) {
	for _, m := range partialRE.FindAllStringSubmatch(source, -1) {
		name := cmp.Or(m[1], m[2], m[3])
		names, dynamic = append(names, name), dynamic || name == ""
	}
	return names, dynamic
}

func WithMemories(partials map[string]string, memories string) map[string]string {
	out := map[string]string{MemoriesPartial: memories}
	for name, src := range partials {
		out[name] = src
	}
	return out
}

func Parse(path, name, source string) (Definition, error) {
	if !names.Valid(name) {
		return Definition{}, said.Errorf("%q can't be the name of the %s: lowercase letters, digits and dashes", name, said.NounOf(""))
	}
	if strings.TrimSpace(source) == "" {
		return Definition{}, errors.New("the prompt is empty")
	}
	return parseSource(path, name, []byte(source))
}

func checkFrontmatter(raw []byte) error {
	s := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if !strings.HasPrefix(s, "---\n") {
		return nil
	}
	end := strings.Index(s[4:], "\n---")
	if end < 0 {
		return errors.New("frontmatter starts with --- but has no closing --- line")
	}
	var m map[string]any
	if err := yaml.Unmarshal([]byte(s[4:4+end]), &m); err != nil {
		return fmt.Errorf("frontmatter isn't valid YAML: %w", err)
	}
	return nil
}
