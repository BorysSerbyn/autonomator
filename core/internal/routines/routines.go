package routines

import (
	"bytes"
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

	"github.com/google/dotprompt/go/dotprompt"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

const (
	Ext             = ".prompt"
	Namespace       = "autonomator"
	partialPrefix   = "_"
	MemoriesPartial = "memories"
)

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

type Routine struct {
	Name             string
	Path             string
	Servers          []string
	Tools            []string
	Model            string
	Description      string
	File             map[string]any
	Params           []Param
	Platforms        []string
	Backends         []string
	Version, Changes string
	Plugins          map[string]any
	Outcome          llm.Contract
	Source           string
	Hook             bool
	HookKeys         map[string]any
}

var HookOnlyKeys = []string{"on", "batch"}

func (r Routine) Key(field string) string {
	if r.Hook {
		return "hooks." + r.Name + "." + field
	}
	return "routines." + r.Name + "." + field
}

type Field struct {
	Name        string
	Written     string
	Type        string
	Description string
}

var Fields = []Field{
	{Name: "servers", Type: "list", Description: "The servers its tools come from: the app's plugins and the MCP servers added " +
		"with `plugins add`. Needed when it lists tools."},
	{Name: "parameters", Type: "list of parameters", Description: "Values that differ per person or project, each a " +
		"per-routine setting (routines.<routine>.params.<name>); see Parameters."},
	{Name: "platforms", Type: "list", Description: "The platforms it runs on (" + strings.Join(Platforms, ", ") + "); left out, all."},
	{Name: "backends", Type: "list", Description: "The llm.backend values it works with; left out, all. A template " +
		"that doesn't list the selected backend won't install."},
	{Name: "plugins", Written: Namespace + ".plugins.<name>", Type: "section", Description: "Settings for an in-process " +
		"plugin that takes them from routines; the plugin must be one of its servers."},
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
	Required    bool     "json:\"required\" desc:\"Required is true for a parameter without a default; DefaultText is the\\ndefault written as `templates install --set` takes it. Both are worked\\nout when the routine is parsed.\""
	DefaultText string   `json:"defaultText,omitempty"`
}

type paramInput struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Default     any      `json:"default,omitempty"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
}

func (p Param) Setting(routine string) settings.Setting {
	return settings.Setting{
		Key: "routines." + routine + ".params." + p.Name, Type: settings.Type(p.Type),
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

func (r Routine) RunsHere() bool {
	return len(r.Platforms) == 0 || slices.Contains(r.Platforms, Platform())
}

func (r Routine) Supports(backend string) bool {
	return backend != llm.NoBackend && (len(r.Backends) == 0 || slices.Contains(r.Backends, backend))
}

func (r Routine) Settings() []settings.Setting {
	if r.Hook {
		return settings.HookSettings(r.Name, r.File, true)
	}
	out := settings.RoutineSettings(r.Name, r.File)
	for _, p := range r.Params {
		out = append(out, p.Setting(r.Name))
	}
	return out
}

func (r Routine) Scheduled() bool { _, ok := r.File["schedule"]; return ok }

type FileError struct {
	Path string
	Err  error
}

func (e *FileError) Error() string { return fmt.Sprintf("%s: %v", e.Path, e.Err) }
func (e *FileError) Unwrap() error { return e.Err }

type Set struct {
	Routines []Routine
	Partials map[string]string
	Errors   []*FileError
}

func Dir(dataDir string) string { return filepath.Join(dataDir, "routines") }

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
		fail := func(err error) { set.Errors = append(set.Errors, &FileError{Path: path, Err: err}) }

		if name, ok := strings.CutPrefix(stem, partialPrefix); ok {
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
		set.Routines = append(set.Routines, r)
	}
	sort.Slice(set.Routines, func(i, j int) bool { return set.Routines[i].Name < set.Routines[j].Name })
	return set, nil
}

func ValidName(name string) bool { return nameRE.MatchString(name) }

func (s *Set) Find(name string) (Routine, error) {
	for _, r := range s.Routines {
		if r.Name == name {
			return r, nil
		}
	}
	for _, e := range s.Errors {
		if filepath.Base(e.Path) == name+Ext {
			return Routine{}, e
		}
	}
	names := make([]string, 0, len(s.Routines))
	for _, r := range s.Routines {
		names = append(names, r.Name)
	}
	if len(names) == 0 {
		return Routine{}, fmt.Errorf("no routine %q: there are no routines installed", name)
	}
	return Routine{}, fmt.Errorf("no routine %q (have: %s)", name, strings.Join(names, ", "))
}

func loadPartial(path, name string) (string, error) {
	if !nameRE.MatchString(name) {
		return "", errors.New("partial names are lowercase letters, digits and dashes")
	}
	if name == MemoriesPartial {
		return "", fmt.Errorf("the %q partial is provided by the app", MemoriesPartial)
	}
	b, err := os.ReadFile(path)
	return string(b), err
}

func parse(path, name string) (Routine, error) {
	if !nameRE.MatchString(name) {
		return Routine{}, errors.New("routine names are lowercase letters, digits and dashes (variants like name.variant.prompt aren't supported)")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Routine{}, err
	}
	return parseSource(path, name, raw, false)
}

func parseSource(path, name string, raw []byte, hook bool) (Routine, error) {
	if err := checkFrontmatter(raw); err != nil {
		return Routine{}, err
	}
	doc, err := dotprompt.ParseDocument(string(raw))
	if err != nil {
		return Routine{}, err
	}
	if _, nested := doc.Raw[Namespace]; nested {
		return Routine{}, fmt.Errorf("write %s fields as dotted keys (%s.servers: [...]), not a nested %s: block", Namespace, Namespace, Namespace)
	}
	ext := doc.Ext[Namespace]
	plugins := map[string]any{}
	var outcome map[string]any
	for ns, entries := range doc.Ext {
		switch {
		case ns == Namespace:
		case ns == Namespace+".outcome":
			outcome = map[string]any{}
			for field, v := range entries {
				outcome[field] = v
			}
		case ns == Namespace+".plugins":
			for name, section := range entries {
				plugins[name] = section
			}
		case hook && ns == Namespace+".on":
			on := map[string]any{}
			for field, v := range entries {
				on[field] = v
			}
			if _, dup := ext["on"]; dup {
				return Routine{}, fmt.Errorf("%s.on is written twice", Namespace)
			}
			if ext == nil {
				ext = map[string]any{}
			}
			ext["on"] = on
		case strings.HasPrefix(ns, Namespace+"."):
			for field := range entries {
				return Routine{}, fmt.Errorf("%s.* fields: unknown field %q", Namespace, strings.TrimPrefix(ns, Namespace+".")+"."+field)
			}
		}
	}
	fields := map[string]bool{}
	for _, f := range Fields {
		fields[f.Name] = true
	}
	settingNames := settings.RoutineFieldNames()
	if hook {
		settingNames = settings.HookFieldNames(true)
	}
	for _, n := range settingNames {
		fields[n] = true
	}
	hookKeys := map[string]any{}
	file := map[string]any{}
	var servers, platforms, backends []string
	var version, changes string
	var params []Param
	for k, v := range ext {
		switch {
		case k == "version" || k == "changes":
			text, ok := v.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return Routine{}, fmt.Errorf("%s.%s: want text (quote a version: \"1.2.0\")", Namespace, k)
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
				return Routine{}, fmt.Errorf("%s.servers: %w", Namespace, err)
			}
		case hook && k == "parameters":
			return Routine{}, fmt.Errorf("%s.* fields: unknown field %q (a hook has no parameters)", Namespace, k)
		case k == "parameters":
			var written []paramInput
			if err := decodeStrict(map[string]any{"p": v}, &struct {
				P *[]paramInput `json:"p"`
			}{&written}); err != nil {
				return Routine{}, fmt.Errorf("%s.parameters: %w", Namespace, err)
			}
			for _, in := range written {
				params = append(params, Param{Name: in.Name, Type: in.Type, Default: in.Default, Description: in.Description, Enum: in.Enum})
			}
		case k == "plugins":
			m, ok := v.(map[string]any)
			if !ok {
				return Routine{}, fmt.Errorf("%s.plugins: want a section per plugin (%s.plugins.<name>: ...)", Namespace, Namespace)
			}
			for name, section := range m {
				if _, dup := plugins[name]; dup {
					return Routine{}, fmt.Errorf("%s.plugins.%s is written twice", Namespace, name)
				}
				plugins[name] = section
			}
		case k == "outcome":
			m, ok := v.(map[string]any)
			if !ok {
				return Routine{}, fmt.Errorf("%s.outcome: want a section (done, nothingToDo, writes)", Namespace)
			}
			if outcome != nil {
				return Routine{}, fmt.Errorf("%s.outcome is written twice", Namespace)
			}
			outcome = m
		case k == "platforms":
			if err := decodeStrict(map[string]any{"p": v}, &struct {
				P *[]string `json:"p"`
			}{&platforms}); err != nil {
				return Routine{}, fmt.Errorf("%s.platforms: %w", Namespace, err)
			}
		case k == "backends":
			if err := decodeStrict(map[string]any{"b": v}, &struct {
				B *[]string `json:"b"`
			}{&backends}); err != nil {
				return Routine{}, fmt.Errorf("%s.backends: %w", Namespace, err)
			}
		case hook && slices.Contains(HookOnlyKeys, k):
			hookKeys[k] = v
		case k == "permissions":
			return Routine{}, fmt.Errorf("a prompt has no %s.permissions: it needs what the plugins in %s.servers declare (their plugin.yaml, config entry or Go plugin), shown when it's reviewed", Namespace, Namespace)
		case hook && k == "schedule":
			return Routine{}, fmt.Errorf("a hook has no %s.schedule: it runs when its events come (%s.on)", Namespace, Namespace)
		case fields[k]:
			file[k] = v
		default:
			return Routine{}, fmt.Errorf("%s.* fields: unknown field %q", Namespace, k)
		}
	}
	if len(servers) == 0 && len(doc.Tools) > 0 {
		return Routine{}, fmt.Errorf("lists tools but no %s.servers", Namespace)
	}
	if err := llm.CheckToolNames(servers, doc.Tools); err != nil {
		return Routine{}, fmt.Errorf("tools: %w", err)
	}
	contract, err := parseOutcome(outcome, doc.Tools)
	if err != nil {
		return Routine{}, err
	}
	r := Routine{
		Name: name, Path: path, Servers: servers, Tools: doc.Tools, Model: doc.Model, Description: doc.Description,
		File: file, Params: params, Platforms: platforms, Backends: backends, Version: version, Changes: changes,
		Source: string(raw), Outcome: contract,
	}
	if hook {
		r.Hook, r.HookKeys = true, hookKeys
	}
	if len(plugins) > 0 {
		r.Plugins = plugins
	}
	if _, err := CheckParams(params); err != nil {
		return Routine{}, err
	}
	for name := range plugins {
		if !slices.Contains(servers, name) {
			return Routine{}, fmt.Errorf("%s.plugins.%s: %s isn't one of %s.servers", Namespace, name, name, Namespace)
		}
	}
	for _, p := range platforms {
		if !slices.Contains(Platforms, p) {
			return Routine{}, fmt.Errorf("%s.platforms: unknown platform %q (want %s)", Namespace, p, strings.Join(Platforms, " or "))
		}
	}
	if def, ok := settings.Lookup("llm.backend"); ok {
		var named []string
		for _, b := range backends {
			b = def.Canonical(b)
			if !slices.Contains(def.Enum, b) {
				return Routine{}, fmt.Errorf("%s.backends: unknown backend %q (want %s)", Namespace, b, strings.Join(def.Enum, " or "))
			}
			if !slices.Contains(named, b) {
				named = append(named, b)
			}
		}
		r.Backends = named
	}
	if _, ok := file["staleness"]; ok && !r.Scheduled() && !hook {
		return Routine{}, fmt.Errorf("%s.staleness needs %s.schedule", Namespace, Namespace)
	}
	for _, def := range r.Settings() {
		if def.Default == nil {
			continue
		}
		if _, err := def.Normalize(def.Default); err != nil {
			return Routine{}, err
		}
	}
	return r, nil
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

func RequireOutcome(r Routine) error {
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
			params[i].DefaultText = p.Setting("x").Text(p.Default)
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
		def := p.Setting("x")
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

func (s *Set) PromptPartials(memories string) map[string]string {
	out := map[string]string{MemoriesPartial: memories}
	for name, src := range s.Partials {
		out[name] = src
	}
	return out
}

func Parse(name, source string) (Routine, error) {
	if !nameRE.MatchString(name) {
		return Routine{}, fmt.Errorf("%q can't name a routine: lowercase letters, digits and dashes", name)
	}
	if strings.TrimSpace(source) == "" {
		return Routine{}, errors.New("the routine file is empty")
	}
	return parseSource(name+Ext, name, []byte(source), false)
}

func ParseHook(path, name, source string) (Routine, error) {
	if !nameRE.MatchString(name) {
		return Routine{}, fmt.Errorf("%q can't name a hook: lowercase letters, digits and dashes", name)
	}
	if strings.TrimSpace(source) == "" {
		return Routine{}, errors.New("the hook's prompt is empty")
	}
	return parseSource(path, name, []byte(source), true)
}

func Create(dir, name, source string) (Routine, error) {
	if r, err := Parse(name, source); err != nil {
		return Routine{}, err
	} else if err := RequireOutcome(r); err != nil {
		return Routine{}, err
	}
	path := filepath.Join(dir, name+Ext)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Routine{}, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return Routine{}, fmt.Errorf("routine %q already exists (%s); update it instead", name, path)
	}
	if err != nil {
		return Routine{}, err
	}
	if _, err := f.WriteString(source); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return Routine{}, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return Routine{}, err
	}
	return parse(path, name)
}

func Update(dir, name, source string) (Routine, error) {
	if r, err := Parse(name, source); err != nil {
		return Routine{}, err
	} else if err := RequireOutcome(r); err != nil {
		return Routine{}, err
	}
	path := filepath.Join(dir, name+Ext)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Routine{}, fmt.Errorf("no routine %q to update; create it instead", name)
		}
		return Routine{}, err
	}
	if err := atomicfile.Write(path, []byte(source)); err != nil {
		return Routine{}, err
	}
	return parse(path, name)
}

func Delete(dir, name string) (string, error) {
	if !nameRE.MatchString(name) {
		return "", fmt.Errorf("%q isn't a routine name", name)
	}
	path := filepath.Join(dir, name+Ext)
	if err := os.Remove(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("no routine %q", name)
		}
		return "", err
	}
	return path, nil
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

var formerKey = regexp.MustCompile(`(?m)^automator\.`)

func Renamespaced(src string) (out string, changed bool) {
	end := strings.Index(src, "\n---")
	if !strings.HasPrefix(src, "---") || end < 0 {
		return src, false
	}
	head := formerKey.ReplaceAllString(src[:end], Namespace+".")
	return head + src[end:], head != src[:end]
}
