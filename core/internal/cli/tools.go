package cli

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/BorysSerbyn/autonomator/core/internal/procgroup"
)

type cliTool struct {
	cmd    *cobra.Command
	key    string
	args   []cliArg
	flags  map[string]*pflag.Flag
	forMCP bool
}

type cliArg struct {
	prop, use string
	required  bool
}

func commandKey(c *cobra.Command) string {
	path := strings.Fields(c.CommandPath())[1:]
	if len(path) > 0 && slices.Contains(formerTrees, path[0]) {
		path[0] = edge.Tree
	}
	return strings.Join(path, " ")
}

func toolName(parts ...string) string {
	return strings.ReplaceAll(strings.Join(parts, "_"), "-", "_")
}

func newTool(c *cobra.Command, forMCP bool) cliTool {
	t := cliTool{cmd: c, key: commandKey(c), flags: map[string]*pflag.Flag{}, forMCP: forMCP}
	for _, use := range strings.Fields(c.Use)[1:] {
		raw := strings.Trim(use, "[]<>.")
		if a := (cliArg{prop: toolName(strings.Split(raw, "|")[0]), use: use, required: !strings.HasPrefix(use, "[")}); t.takes(a.prop) {
			t.args = append(t.args, a)
		}
	}
	c.LocalFlags().VisitAll(func(f *pflag.Flag) {
		if !t.leftOut(f) {
			t.flags[toolName(f.Name)] = f
		}
	})
	return t
}

func (t cliTool) leftOut(f *pflag.Flag) bool {
	switch {
	case f.Hidden, f.Name == "help", hiddenFromTools(f):
		return true
	case t.forMCP:
		return keptFromMCP(f)
	}
	return f.Name == "json" || !t.takes(toolName(f.Name))
}

func (t cliTool) takes(prop string) bool {
	only := strings.Fields(t.cmd.Annotations[annServedArgs])
	return t.forMCP || len(only) == 0 || slices.Contains(only, prop)
}

func (t cliTool) name() string { return commandToolName(t.cmd) }

func commandToolName(c *cobra.Command) string { return toolName(strings.Fields(commandKey(c))...) }

func (t cliTool) schema() map[string]any {
	props := map[string]any{}
	var required []string
	for _, a := range t.args {
		props[a.prop] = map[string]any{"type": "string"}
		if a.required {
			required = append(required, a.prop)
		}
	}
	for prop, f := range t.flags {
		props[prop] = t.flagSchema(f)
	}
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func (t cliTool) flagSchema(f *pflag.Flag) map[string]any {
	m := map[string]any{"description": f.Usage}
	switch f.Value.Type() {
	case "bool":
		m["type"] = "boolean"
	case "int", "int64", "int32", "uint":
		m["type"] = "integer"
	case "stringArray", "stringSlice":
		m["type"] = "array"
		m["items"] = map[string]any{"type": "string"}
	default:
		m["type"] = "string"
	}
	if d := f.DefValue; d != "" && d != "[]" && d != "false" {
		m["description"] = fmt.Sprintf("%s (default %s)", f.Usage, d)
	}
	if values := t.offered(f); len(values) > 0 {
		m["enum"] = values
	}
	return m
}

func (t cliTool) checkArgs(args map[string]any) error {
	positional := map[string]bool{}
	for _, a := range t.args {
		positional[a.prop] = true
	}
	for k, v := range args {
		if v == nil {
			continue
		}
		var want string
		if positional[k] {
			want = "string"
		} else if f, ok := t.flags[k]; ok {
			want = t.flagSchema(f)["type"].(string)
			if values, given := t.offered(f), fmt.Sprint(v); len(values) > 0 && !slices.Contains(values, given) {
				return fmt.Errorf("argument %q must be one of %s", k, strings.Join(values, ", "))
			}
		} else {
			return fmt.Errorf("unknown argument %q", k)
		}
		ok := false
		switch want {
		case "string":
			_, ok = v.(string)
		case "boolean":
			_, ok = v.(bool)
		case "integer":
			n, isNum := v.(float64)
			ok = isNum && n == float64(int64(n))
		case "array":
			items, isList := v.([]any)
			ok = isList
			for _, e := range items {
				if _, isStr := e.(string); !isStr {
					ok = false
				}
			}
		}
		if !ok {
			kinds := map[string]string{"string": "a string", "boolean": "true or false", "integer": "a whole number", "array": "a list of strings"}
			return fmt.Errorf("argument %q must be %s", k, kinds[want])
		}
	}
	return nil
}

func (t cliTool) argv(configPath string, args map[string]any, extra ...string) (argv []string, stdin string, err error) {
	out := append([]string{"--config", configPath}, strings.Fields(t.key)...)
	props := make([]string, 0, len(t.flags))
	for p := range t.flags {
		props = append(props, p)
	}
	sort.Strings(props)
	for _, p := range props {
		v, ok := args[p]
		if !ok || v == nil {
			continue
		}
		name := "--" + t.flags[p].Name
		if via := t.flags[p].Annotations[annViaStdin]; len(via) > 0 {
			stdin = fmt.Sprint(v)
			out = append(out, "--"+via[0]+"=-")
			continue
		}
		switch v := v.(type) {
		case bool:
			out = append(out, fmt.Sprintf("%s=%v", name, v))
		case []any:
			for _, e := range v {
				out = append(out, fmt.Sprintf("%s=%v", name, e))
			}
		case float64:
			out = append(out, fmt.Sprintf("%s=%d", name, int64(v)))
		default:
			out = append(out, fmt.Sprintf("%s=%v", name, v))
		}
	}
	out = append(append(out, extra...), "--")
	for _, a := range t.args {
		v, ok := args[a.prop]
		if !ok || v == nil || v == "" {
			if a.required {
				return nil, "", fmt.Errorf("%s is required", a.prop)
			}
			break
		}
		out = append(out, fmt.Sprint(v))
	}
	return out, stdin, nil
}

func (t cliTool) offered(f *pflag.Flag) []string {
	if !t.forMCP {
		return nil
	}
	return f.Annotations[annMCPValues]
}

func (t cliTool) command(ctx context.Context, exe string, configPath string, args map[string]any, extra ...string) (*exec.Cmd, error) {
	argv, stdin, err := t.argv(configPath, args, extra...)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, exe, argv...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	procgroup.Interruptible(cmd)
	cmd.WaitDelay = 15 * time.Second
	return cmd, nil
}
