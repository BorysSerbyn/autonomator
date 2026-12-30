package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Fixed map[string]map[string]any

func ParseFixed(written any, servers []string) (Fixed, error) {
	raw, err := json.Marshal(written)
	if err != nil {
		return nil, err
	}
	var f Fixed
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, errors.New("want each plugin's arguments and their values, like {cogsworth: {project: acme}}")
	}
	if len(f) == 0 {
		return nil, errors.New("want each plugin's arguments and their values, like {cogsworth: {project: acme}}, or leave it out")
	}
	for _, plugin := range slices.Sorted(maps.Keys(f)) {
		switch {
		case !slices.Contains(servers, plugin):
			return nil, fmt.Errorf("%s isn't one of its servers", plugin)
		case len(f[plugin]) == 0:
			return nil, fmt.Errorf("%s: give an argument and its value, like {project: acme}", plugin)
		}
		for _, name := range slices.Sorted(maps.Keys(f[plugin])) {
			value := asJSON(f[plugin][name])
			switch {
			case f[plugin][name] == nil:
				return nil, fmt.Errorf("%s: %s has no value", plugin, name)
			case strings.Contains(value, "{{"):
				return nil, fmt.Errorf("%s: %s is %s: a fixed value is written out, since a parameter can be changed without trusting it again", plugin, name, value)
			}
		}
	}
	if exact := []byte(asJSON(f)); !bytes.Equal(exact, raw) {
		return nil, errors.New("a number in it is too long to be kept exactly: quote it")
	}
	return f, nil
}

func (f Fixed) Each(yield func(argument, value string) bool) {
	for _, plugin := range slices.Sorted(maps.Keys(f)) {
		for _, name := range slices.Sorted(maps.Keys(f[plugin])) {
			if !yield(plugin+"'s "+name, asJSON(f[plugin][name])) {
				return
			}
		}
	}
}

func (s BuiltinSet) CheckFixed(names []string, fixed Fixed) error {
	var around []string
	for _, n := range names {
		if !slices.ContainsFunc(s.Tools, func(t BuiltinTool) bool { return t.Name == n && t.WebOnly }) {
			around = append(around, n)
		}
	}
	if len(fixed) == 0 || len(around) == 0 {
		return nil
	}
	return fmt.Errorf("its built-in tools (%s) reach this computer's files and commands, and so could get around what it fixes for %s: a prompt with fixed values can have none that do",
		strings.Join(around, ", "), strings.Join(slices.Sorted(maps.Keys(fixed)), " and "))
}

func holdAll(found map[string]discovered, fixed Fixed) error {
	holds := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		d := found[name]
		var err error
		if d.held, err = hold(d.entry, d.tool, fixed[d.server]); err != nil {
			return err
		}
		found[name], holds[d.server] = d, true
	}
	for _, plugin := range slices.Sorted(maps.Keys(fixed)) {
		if !holds[plugin] {
			return &ToolsError{"it fixes values for " + plugin + ", but lists none of its tools"}
		}
	}
	return nil
}

type held struct {
	values map[string]any
	schema map[string]any
}

func hold(entry string, t *sdk.Tool, values map[string]any) (held, error) {
	schema, err := ToMap(t.InputSchema)
	if err != nil || len(values) == 0 {
		return held{schema: schema}, err
	}
	declared, _ := schema["properties"].(map[string]any)
	open := maps.Clone(declared)
	for _, name := range slices.Sorted(maps.Keys(values)) {
		takes, ok := declared[name]
		if !ok {
			return held{}, &ToolsError{fmt.Sprintf("%s takes no %s, so it can't be held to one: fix only what every tool of its plugin that the prompt lists takes", entry, name)}
		}
		if err := fits(schema, name, takes, values[name]); err != nil {
			return held{}, &ToolsError{fmt.Sprintf("%s doesn't take %s as its %s: %v", entry, asJSON(values[name]), name, err)}
		}
		delete(open, name)
	}
	schema["properties"] = open
	if required, ok := schema["required"].([]any); ok {
		schema["required"] = slices.DeleteFunc(slices.Clone(required), func(r any) bool {
			name, _ := r.(string)
			_, fixed := values[name]
			return fixed
		})
	}
	return held{values: values, schema: schema}, nil
}

func fits(schema map[string]any, name string, takes, value any) error {
	alone := map[string]any{"properties": map[string]any{name: takes}}
	for _, shared := range []string{"$defs", "definitions"} {
		if defined, ok := schema[shared]; ok {
			alone[shared] = defined
		}
	}
	var s jsonschema.Schema
	if err := json.Unmarshal([]byte(asJSON(alone)), &s); err != nil {
		return err
	}
	resolved, err := s.Resolve(nil)
	if err != nil {
		return err
	}
	return resolved.Validate(map[string]any{name: value})
}

func (h held) describe(description string) string {
	for _, name := range slices.Sorted(maps.Keys(h.values)) {
		description = strings.TrimSpace(fmt.Sprintf("%s\n(%s is always %s here, set for you.)", description, name, asJSON(h.values[name])))
	}
	return description
}

func (h held) sent(args map[string]any) (map[string]any, error) {
	if len(h.values) == 0 {
		return args, nil
	}
	open, _ := h.schema["properties"].(map[string]any)
	out := maps.Clone(h.values)
	for _, name := range slices.Sorted(maps.Keys(args)) {
		value, fixed := h.values[name]
		_, takes := open[name]
		switch {
		case fixed && asJSON(value) != asJSON(args[name]):
			return nil, fmt.Errorf("%s is fixed to %s for this run and can't be changed: call it without %s", name, asJSON(value), name)
		case !fixed && !takes:
			return nil, fmt.Errorf("it takes no %s", name)
		}
		out[name] = args[name]
	}
	return out, nil
}

func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
