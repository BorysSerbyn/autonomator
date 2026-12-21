package cli

import (
	"cmp"
	"embed"
	"fmt"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

//go:embed guide/automations.md guide/plugins.md guide/programs.md guide/hooks.md guide/apps.md guide/new-notes.prompt guide/testdata/notes-server/main.go guide/testdata/notes-server/plugin.yaml
var guideFiles embed.FS

type guideTopic struct {
	Name, Summary, file string
}

var guideTopics = []guideTopic{
	{Name: edge.Tree, Summary: "Writing an " + edge.Noun + ": its file, what sets it off, and its prompt (keys, inputs, models and tools, how a run ends); turning it on", file: edge.Tree + ".md"},
	{Name: "plugins", Summary: "Giving " + edge.Nouns + " new tools: adding an MCP server, or writing one and installing it as a plugin folder", file: "plugins.md"},
	{Name: "programs", Summary: "Writing an " + edge.Noun + " that runs a program (an executable) rather than a prompt: its " + automations.ProgramFile, file: "programs.md"},
	{Name: edge.EventNouns, Summary: "Writing a " + edge.EventNoun + " (a prompt or a program run on a stream's events), the stream it acts on (a program that prints events), and the event format", file: edge.EventNouns + ".md"},
	{Name: "apps", Summary: "Adding an app (software outside " + product.Command + " that installations depend on): its app.yaml and its start and stop scripts", file: "apps.md"},
}

type GuideOutput struct {
	Topics   []GuideTopic   `json:"topics,omitempty" desc:"Topics are the guide's topics, when no topic is given."`
	Topic    string         `json:"topic,omitempty" desc:"Topic is the topic shown, with its title and sections."`
	Title    string         `json:"title,omitempty"`
	Sections []GuideSection `json:"sections,omitempty"`
}

type GuideTopic struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
}

type GuideSection struct {
	Title  string       `json:"title"`
	Text   string       `json:"text" desc:"Text is the section as plain text (Markdown), its tables included."`
	Tables []GuideTable `json:"tables,omitempty" desc:"Tables are the section's generated tables, as data."`
}

type GuideTable struct {
	ID      string     `json:"id"`
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
}

func newGuideCmd() *cobra.Command {
	names := make([]string, len(guideTopics))
	var list strings.Builder
	for i, t := range guideTopics {
		names[i] = t.Name
		fmt.Fprintf(&list, "\n  %-11s %s", t.Name, t.Summary)
	}
	valid := slices.Concat(names, slices.Sorted(maps.Keys(formerTopics)))
	cmd := &cobra.Command{
		Use:   "guide [<topic>]",
		Short: "How to write an " + edge.Noun + " or add a plugin, by topic; a tool's name as the topic gives its full help",
		Long: "Without a topic, lists the topics; with one, prints it. Read `guide " + edge.Tree + "` before writing an " +
			edge.Noun + ", `guide plugins` before adding an MCP server, `guide programs` before writing a program, `guide apps` before adding an app and `guide " + edge.EventNouns + "` " +
			"before writing a stream or an " + edge.Noun + " on its events. A command's MCP tool name (" + edge.Tree + "_create) prints " +
			"that command's help, for clients without a shell. Topics:" + list.String(),
		Example:     "  " + product.Command + " guide " + edge.Tree,
		Annotations: readOnly(),
		ValidArgs:   valid,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return fmt.Errorf("give one topic: %s", strings.Join(names, ", "))
			}
			if len(args) == 1 && !slices.Contains(valid, args[0]) && toolCommand(cmd.Root(), args[0]) == nil {
				return fmt.Errorf("no topic or tool %q (topics: %s)", args[0], strings.Join(names, ", "))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				out := GuideOutput{}
				for _, t := range guideTopics {
					out.Topics = append(out.Topics, GuideTopic{Name: t.Name, Summary: t.Summary})
				}
				return emit(cmd, out, "Topics ("+product.Command+" guide <topic>):"+list.String())
			}
			if c := toolCommand(cmd.Root(), args[0]); c != nil {
				help := cmp.Or(c.Long, c.Short) + "\n\n" + c.UsageString()
				return emit(cmd, GuideOutput{Topic: args[0], Title: c.Short, Sections: []GuideSection{{Title: c.CommandPath(), Text: help}}}, help)
			}
			i := slices.Index(names, cmp.Or(formerTopics[args[0]], args[0]))
			out, err := renderGuide(guideTopics[i], guideSources{plugins: pluginsFrom(cmd.Context())})
			if err != nil {
				return err
			}
			return emit(cmd, out, guideText(out))
		},
	}
	jsonFlag(cmd.Flags(), GuideOutput{})
	return mcpTool(cmd)
}

func toolCommand(root *cobra.Command, name string) *cobra.Command {
	for _, c := range root.Commands() {
		if c.Hidden {
			continue
		}
		if c.Runnable() && commandToolName(c) == name {
			return c
		}
		if found := toolCommand(c, name); found != nil {
			return found
		}
	}
	return nil
}

type guideSources struct {
	plugins []pluginapi.Plugin
}

func renderGuide(t guideTopic, src guideSources) (GuideOutput, error) {
	raw, err := guideFiles.ReadFile("guide/" + t.file)
	if err != nil {
		return GuideOutput{}, err
	}
	out := GuideOutput{Topic: t.Name}
	var cur *GuideSection
	var text []string
	flush := func() {
		if cur != nil {
			cur.Text = strings.TrimSpace(strings.Join(text, "\n"))
			out.Sections = append(out.Sections, *cur)
		}
		text = nil
	}
	values := guideValues()
	for _, line := range strings.Split(string(raw), "\n") {
		switch {
		case strings.HasPrefix(line, "# ") && out.Title == "":
			out.Title = strings.TrimPrefix(line, "# ")
			cur = &GuideSection{Title: out.Title}
			continue
		case strings.HasPrefix(line, "## "):
			flush()
			cur = &GuideSection{Title: strings.TrimPrefix(line, "## ")}
			continue
		case cur == nil:
			return out, fmt.Errorf("guide/%s: text before the title", t.file)
		}
		if id, ok := placeholder(line, "table"); ok {
			tbl, err := src.table(id)
			if err != nil {
				return out, fmt.Errorf("guide/%s: %w", t.file, err)
			}
			cur.Tables = append(cur.Tables, tbl)
			text = append(text, tableText(tbl))
			continue
		}
		if file, ok := placeholder(line, "file"); ok {
			b, err := guideFiles.ReadFile(path.Join("guide", file))
			if err != nil {
				return out, fmt.Errorf("guide/%s: %w", t.file, err)
			}
			lang := strings.TrimPrefix(path.Ext(file), ".")
			if lang == "prompt" {
				lang = "handlebars"
			}
			text = append(text, "```"+lang+"\n"+strings.TrimRight(string(b), "\n")+"\n```")
			continue
		}
		line, err := fillValues(line, values)
		if err != nil {
			return out, fmt.Errorf("guide/%s: %w", t.file, err)
		}
		text = append(text, line)
	}
	flush()
	return out, nil
}

func placeholder(line, kind string) (string, bool) {
	arg, ok := strings.CutPrefix(strings.TrimSpace(line), "%{"+kind+":")
	if !ok || !strings.HasSuffix(arg, "}") {
		return "", false
	}
	return strings.TrimSuffix(arg, "}"), true
}

func fillValues(line string, values map[string]string) (string, error) {
	var b strings.Builder
	for {
		i := strings.Index(line, "%{")
		if i < 0 {
			b.WriteString(line)
			return b.String(), nil
		}
		j := strings.Index(line[i:], "}")
		if j < 0 {
			return "", fmt.Errorf("unclosed %%{ in %q", line)
		}
		name := line[i+2 : i+j]
		v, ok := values[name]
		if !ok {
			return "", fmt.Errorf("no value %%{%s}", name)
		}
		b.WriteString(line[:i] + v)
		line = line[i+j+1:]
	}
}

func guideValues() map[string]string {
	types := make([]string, len(settings.Types))
	for i, t := range settings.Types {
		types[i] = string(t)
	}
	return map[string]string{
		"command":        product.Command,
		"outcomeTool":    llm.OutcomeTool,
		"outcomes":       codeList([]string{llm.OutcomeDone, llm.OutcomeNothingToDo, llm.OutcomeFailed}, "or"),
		"callCap":        fmt.Sprint(llm.CallResultCap >> 10),
		"runCap":         fmt.Sprint(llm.RunResultCap >> 10),
		"paramTypes":     codeList(types, "or"),
		"resultEnv":      programs.ResultEnv,
		"triggerEnv":     programs.TriggerEnv,
		"forEnv":         programs.ForEnv,
		"runIDEnv":       programs.RunIDEnv,
		"notifyEnv":      programs.NotifyEnv,
		"notifyLimit":    fmt.Sprint(notifications.MaxPerRun),
		"notifyTool":     engine.NotifyTool,
		"dryRunFlag":     programs.DryRunFlag,
		"programPath":    programs.DefaultPath,
		"outputHalf":     fmt.Sprint(programs.OutputCap / 2 >> 10),
		"cursorEnv":      streams.CursorEnv,
		"streamEnv":      streams.NameEnv,
		"untrustedOpen":  engine.UntrustedOpen,
		"untrustedClose": engine.UntrustedClose,
		"eventBlock":     engine.EventBlockTag,
		"loopFactor":     fmt.Sprint(engine.LoopFactor),
		"maxBackoff":     settings.DurationText(streams.MaxLiveBackoff),
	}
}

func codeList(items []string, last string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = "`" + s + "`"
	}
	if len(quoted) < 2 {
		return strings.Join(quoted, "")
	}
	return strings.Join(quoted[:len(quoted)-1], ", ") + " " + last + " " + quoted[len(quoted)-1]
}

func (s guideSources) table(id string) (GuideTable, error) {
	switch id {
	case "fields":
		return hookFieldsTable(), nil
	case "plugins":
		return s.pluginsTable(), nil
	case "inputs":
		return inputsTable()
	case "backends":
		return backendsTable()
	case "builtins":
		return builtinsTable()
	case "manifest":
		return manifestTable()
	case "programFields":
		return fieldsTable(id, programs.Fields), nil
	case "triggerFields":
		return fieldsTable(id, automations.TriggerFields), nil
	case "streamFields":
		return fieldsTable(id, streams.Fields), nil
	case "appFields":
		return fieldsTable(id, apps.Fields), nil
	case "eventSettings":
		return settingsTable(id, settings.EventFields), nil
	case "permissions":
		return permissionsTable(), nil
	}
	return GuideTable{}, fmt.Errorf("no table %q", id)
}

func hookFieldsTable() GuideTable {
	t := GuideTable{ID: "fields", Columns: []string{"Key", "Type", "Default", "Setting", "Meaning"}}
	for _, f := range prompts.Fields {
		key := prompts.Namespace + "." + f.Name
		if f.Written != "" {
			key = f.Written
		}
		t.Rows = append(t.Rows, []string{key, f.Type, "", "no", views.Describe(f.Description)})
	}
	for _, f := range slices.Concat(settings.EnabledFields, settings.ScheduleFields, settings.RunFields, settings.PromptFields) {
		t.Rows = append(t.Rows, []string{prompts.Namespace + "." + f.Name, fieldType(f), fieldDefault(f), "yes", views.Describe(f.Description)})
	}
	return t
}

func fieldType(f settings.Field) string {
	if len(f.Enum) > 0 {
		return string(f.Type) + ": " + strings.Join(f.Enum, ", ")
	}
	return string(f.Type)
}

func fieldDefault(f settings.Field) string {
	switch v := f.Default.(type) {
	case nil:
		return "none"
	case []string:
		return "[" + strings.Join(v, ", ") + "]"
	default:
		return fmt.Sprint(v)
	}
}

func fieldsTable(id string, fields []programs.Field) GuideTable {
	t := GuideTable{ID: id, Columns: []string{"Key", "Type", "Meaning"}}
	for _, f := range fields {
		t.Rows = append(t.Rows, []string{f.Name, f.Type, edge.Fill(f.Description)})
	}
	return t
}

func settingsTable(id string, fields []settings.Field) GuideTable {
	t := GuideTable{ID: id, Columns: []string{"Key", "Type", "Default", "Meaning"}}
	for _, f := range fields {
		t.Rows = append(t.Rows, []string{f.Name, fieldType(f), fieldDefault(f), views.Describe(f.Description)})
	}
	return t
}

func (s guideSources) pluginsTable() GuideTable {
	t := GuideTable{ID: "plugins", Columns: []string{"Server", "What it is"}}
	for _, p := range s.plugins {
		t.Rows = append(t.Rows, []string{p.Name, p.Description})
	}
	return t
}

var inputHelp = [][2]string{
	{"today", "the day it runs for"},
	{"since", "the start of the previous workday (on Monday, Friday)"},
	{"now", "the time it runs for: the scheduled time, or when it was started"},
	{"trigger.kind", "what started it: " + codeList([]string{occurrence.StoredClock, occurrence.Manual, occurrence.CatchUp, occurrence.Backfill}, "or")},
	{"trigger.id", "the occurrence's ID, unique per " + edge.Noun + " and trigger"},
	{"trigger.at", "the time it runs for, as {{now}} gives it"},
}

func inputsTable() (GuideTable, error) {
	t := GuideTable{ID: "inputs", Columns: []string{"Input", "Example", "Meaning"}}
	at := time.Date(2026, time.November, 20, 9, 20, 0, 0, time.FixedZone("", 3600))
	in := prompts.Inputs(occurrence.At("", occurrence.OnEvent, at))
	flat := map[string]string{}
	for k, v := range in {
		if m, ok := v.(map[string]any); ok {
			for sub, sv := range m {
				flat[k+"."+sub] = fmt.Sprint(sv)
			}
			continue
		}
		flat[k] = fmt.Sprint(v)
	}
	for _, h := range inputHelp {
		v, ok := flat[h[0]]
		if !ok {
			return t, fmt.Errorf("inputHelp describes %s, which isn't an input", h[0])
		}
		t.Rows = append(t.Rows, []string{"{{" + h[0] + "}}", v, h[1]})
		delete(flat, h[0])
	}
	for k := range flat {
		return t, fmt.Errorf("the input %s has no description (inputHelp)", k)
	}
	return t, nil
}

func backendsTable() (GuideTable, error) {
	def, ok := settings.Lookup("llm.backend")
	if !ok {
		return GuideTable{}, fmt.Errorf("no llm.backend setting")
	}
	t := GuideTable{ID: "backends", Columns: []string{"Backend", "Models", "Default model", "Built-in tools", "What it is"}}
	for _, name := range def.Enum {
		b, ok := registry.Get(name, llm.Env{})
		if !ok {
			return t, fmt.Errorf("no backend %q", name)
		}
		models := make([]string, len(b.Info().ModelProviders))
		for i, p := range b.Info().ModelProviders {
			models[i] = p + "/<model>"
		}
		builtins := "none"
		if b.Info().Builtins != nil {
			builtins = "the ones listed below"
			if b.Info().Builtins.Open {
				builtins = "any of its tool names; common ones below"
			}
		}
		t.Rows = append(t.Rows, []string{name, strings.Join(models, ", "), views.Describe(b.Info().DefaultModel), builtins, def.EnumHelp[name]})
	}
	return t, nil
}

func builtinsTable() (GuideTable, error) {
	def, ok := settings.Lookup("llm.backend")
	if !ok {
		return GuideTable{}, fmt.Errorf("no llm.backend setting")
	}
	t := GuideTable{ID: "builtins", Columns: []string{"Tool", "Backend", "Dry runs", "Allows"}}
	for _, name := range def.Enum {
		b, ok := registry.Get(name, llm.Env{})
		if !ok || b.Info().Builtins == nil {
			continue
		}
		for _, tool := range b.Info().Builtins.Tools {
			dry := "dropped"
			if tool.ReadOnly {
				dry = "kept"
			}
			t.Rows = append(t.Rows, []string{tool.Name, name, dry, tool.Allows})
		}
	}
	return t, nil
}

func permissionsTable() GuideTable {
	t := GuideTable{ID: "permissions", Columns: []string{"Permission", "In System Settings", "Allows"}}
	for _, p := range permissions.All {
		t.Rows = append(t.Rows, []string{p.Name, p.Label, p.Means})
	}
	return t
}

func manifestTable() (GuideTable, error) {
	t := GuideTable{ID: "manifest", Columns: []string{"Field", "Type", "Meaning"}}
	typ := reflect.TypeOf(plugins.Manifest{})
	for i := range typ.NumField() {
		f := typ.Field(i)
		name, help := f.Tag.Get("yaml"), edge.Fill(f.Tag.Get("guide"))
		if name == "" || help == "" {
			return t, fmt.Errorf("plugin.yaml's %s has no yaml name or guide text", f.Name)
		}
		kind := "text"
		switch f.Type.Kind() {
		case reflect.Slice:
			kind = "list of text"
		case reflect.Map:
			kind = "map of NAME: value"
		}
		t.Rows = append(t.Rows, []string{name, kind, help})
	}
	return t, nil
}

func guideText(g GuideOutput) string {
	var b strings.Builder
	b.WriteString("# " + g.Title + "\n")
	for i, s := range g.Sections {
		if i > 0 {
			b.WriteString("\n## " + s.Title)
		}
		b.WriteString("\n" + s.Text + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func tableText(t GuideTable) string {
	if len(t.Rows) == 0 {
		return "- (none)"
	}
	lines := make([]string, len(t.Rows))
	for i, row := range t.Rows {
		var mid []string
		for c := 1; c < len(row)-1; c++ {
			if row[c] != "" {
				mid = append(mid, strings.ToLower(t.Columns[c])+": "+row[c])
			}
		}
		line := "- `" + row[0] + "`"
		if len(mid) > 0 {
			line += " (" + strings.Join(mid, "; ") + ")"
		}
		if len(row) > 1 {
			line += ": " + row[len(row)-1]
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}
