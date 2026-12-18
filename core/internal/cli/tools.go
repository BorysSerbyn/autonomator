package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/BorysSerbyn/autonomator/core/internal/procgroup"
)

type cliTool struct {
	tool    *sdk.Tool
	cmd     *cobra.Command
	key     string
	forced  []string
	args    []cliArg
	flags   map[string]*pflag.Flag
	jsonOut bool
	ro      bool
}

type cliArg struct {
	prop     string
	required bool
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

func newTool(c *cobra.Command, key, name string, ro bool, roFlag, forced string, leftOut func(*pflag.Flag) bool) cliTool {
	t := cliTool{cmd: c, key: key, flags: map[string]*pflag.Flag{}, ro: ro, jsonOut: c.Flag("json") != nil}
	props := map[string]any{}
	var required []string
	for _, tok := range strings.Fields(c.Use)[1:] {
		optional := strings.HasPrefix(tok, "[")
		raw := strings.Trim(tok, "[]<>.")
		prop := toolName(strings.Split(raw, "|")[0])
		schema := map[string]any{"type": "string", "description": "argument " + tok}
		if len(t.args) == 0 && len(c.ValidArgs) > 0 {
			schema["enum"] = c.ValidArgs
		}
		props[prop] = schema
		t.args = append(t.args, cliArg{prop: prop, required: !optional})
		if !optional {
			required = append(required, prop)
		}
	}
	c.LocalFlags().VisitAll(func(f *pflag.Flag) {
		switch {
		case leftOut(f), f.Hidden, f.Name == "help", f.Name == "json", hiddenFromMCP(f):
			return
		case f.Name == roFlag:
			return
		}
		prop := toolName(f.Name)
		t.flags[prop] = f
		props[prop] = flagSchema(f)
	})
	if forced != "" {
		t.forced = []string{"--" + forced}
	}
	desc := c.Short
	if c.Long != "" {
		desc += "\n\n" + c.Long
	}
	if forced != "" {
		desc = fmt.Sprintf("`%s --%s` (read-only). %s", key, forced, desc)
	}
	if c.Example != "" {
		desc += "\n\nCLI examples:\n" + c.Example
	}
	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	ann := &sdk.ToolAnnotations{ReadOnlyHint: ro, OpenWorldHint: ptr(true)}
	if !ro {
		ann.DestructiveHint = ptr(true)
	}
	t.tool = &sdk.Tool{Name: name, Description: desc, InputSchema: schema, Annotations: ann}
	return t
}

func ptr[T any](v T) *T { return &v }

func flagSchema(f *pflag.Flag) map[string]any {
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
			want = flagSchema(f)["type"].(string)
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
	out = append(out, t.forced...)
	if t.jsonOut {
		out = append(out, "--json")
	}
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

func servedTool(c *cobra.Command) cliTool {
	key := commandKey(c)
	return newTool(c, key, key, isReadOnly(c), "", "", func(*pflag.Flag) bool { return false })
}

func (t cliTool) command(ctx context.Context, exe string, env []string, configPath string, args map[string]any, extra ...string) (*exec.Cmd, error) {
	argv, stdin, err := t.argv(configPath, args, extra...)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, exe, argv...)
	cmd.Env = append(os.Environ(), env...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	procgroup.Interruptible(cmd)
	cmd.WaitDelay = 15 * time.Second
	return cmd, nil
}

var formerTrees = []string{edge.ClockNouns, edge.EventNouns}
