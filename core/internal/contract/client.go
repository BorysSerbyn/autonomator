package contract

import (
	"fmt"
	"go/format"
	"reflect"
	"slices"
	"strings"
	"unicode"
)

const (
	goClientFile    = "../autonomator-tray/internal/cli/commands.gen.go"
	swiftClientFile = "../autonomator-ui/Sources/AutonomatorUICore/Commands.gen.swift"
)

type clientCommand struct {
	words       []string
	positionals []positional
	flags       []flagDoc
	output      reflect.Type
}

type positional struct {
	name               string
	optional, variadic bool
}

func clientCommands(ref reference, outputs map[string]any) ([]clientCommand, error) {
	var out []clientCommand
	for _, c := range ref.Commands {
		ps, err := positionals(ref.Binary, c)
		if err != nil {
			return nil, err
		}
		cc := clientCommand{words: strings.Fields(c.Command), positionals: ps}
		for _, f := range c.Flags {
			if f.Name == "--json" || f.Name == "--watch" {
				continue
			}
			if f.Type == "bool" && f.Default == "true" {
				return nil, fmt.Errorf("%s: %s is on by default, which a client can't turn off", c.Command, f.Name)
			}
			cc.flags = append(cc.flags, f)
		}
		if v, ok := outputs[c.Command]; ok {
			cc.output = reflect.TypeOf(v)
		}
		out = append(out, cc)
	}
	return out, nil
}

func positionals(binary string, c commandDoc) ([]positional, error) {
	var out []positional
	for _, tok := range strings.Fields(strings.TrimPrefix(c.Usage, binary+" "+c.Command)) {
		if tok == "[flags]" {
			continue
		}
		var p positional
		if inner, ok := strings.CutPrefix(tok, "["); ok {
			p.optional, tok = true, strings.TrimSuffix(inner, "]")
		}
		tok, p.variadic = strings.CutSuffix(tok, "...")
		tok = strings.TrimSuffix(strings.TrimPrefix(tok, "<"), ">")
		if strings.Contains(tok, "|") {
			tok = "name"
		}
		if tok == "" || strings.ContainsAny(tok, "<>[]") {
			return nil, fmt.Errorf("%s: can't read the argument %q in %q", c.Command, tok, c.Usage)
		}
		p.name = tok
		out = append(out, p)
	}
	for i, p := range out {
		if p.variadic && i != len(out)-1 {
			return nil, fmt.Errorf("%s: only the last argument may repeat", c.Command)
		}
	}
	return out, nil
}

func camel(s string, upperFirst bool) string {
	var b strings.Builder
	upper := upperFirst
	for _, r := range s {
		if r == '-' || r == ' ' || r == '_' {
			upper = true
			continue
		}
		if upper {
			r = unicode.ToUpper(r)
		}
		b.WriteRune(r)
		upper = false
	}
	return b.String()
}

func (p positional) param() string {
	if p.variadic {
		return camel(p.name, false) + "s"
	}
	return camel(p.name, false)
}

func flagField(f flagDoc) string { return camel(strings.TrimPrefix(f.Name, "--"), true) }

func repeated(f flagDoc) bool { return f.Type == "stringArray" || f.Type == "stringSlice" }

func quoted(words []string) string {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = fmt.Sprintf("%q", w)
	}
	return strings.Join(q, ", ")
}

func goClient(ref reference, outputs map[string]any) ([]byte, error) {
	cmds, err := clientCommands(ref, outputs)
	if err != nil {
		return nil, err
	}
	var body strings.Builder
	for _, c := range cmds {
		name := camel(strings.Join(c.words, " "), true)
		var params []string
		for _, p := range c.positionals {
			t := "string"
			if p.variadic {
				t = "[]string"
			}
			params = append(params, p.param()+" "+t)
		}
		if len(c.flags) > 0 {
			fmt.Fprintf(&body, "\ntype %sFlags struct {\n", name)
			for _, f := range c.flags {
				fmt.Fprintf(&body, "\t%s %s\n", flagField(f), goFlagType(f))
			}
			body.WriteString("}\n")
			params = append(params, "f "+name+"Flags")
		}
		result := "error"
		if c.output != nil {
			result = "(" + goContractType(c.output) + ", error)"
		}
		fmt.Fprintf(&body, "\nfunc (c CLI) %s(%s) %s {\n\targs := []string{%s}\n", name, strings.Join(params, ", "), result, quoted(c.words))
		for _, f := range c.flags {
			field := "f." + flagField(f)
			switch {
			case f.Type == "bool":
				fmt.Fprintf(&body, "\tif %s {\n\t\targs = append(args, %q)\n\t}\n", field, f.Name)
			case f.Type == "int":
				fmt.Fprintf(&body, "\tif %s != nil {\n\t\targs = append(args, %q, strconv.Itoa(*%s))\n\t}\n", field, f.Name, field)
			case repeated(f):
				fmt.Fprintf(&body, "\tfor _, v := range %s {\n\t\targs = append(args, %q, v)\n\t}\n", field, f.Name)
			default:
				fmt.Fprintf(&body, "\tif %s != \"\" {\n\t\targs = append(args, %q, %s)\n\t}\n", field, f.Name, field)
			}
		}
		body.WriteString("\tvar trailing []string\n")
		for _, p := range c.positionals {
			switch {
			case p.variadic:
				fmt.Fprintf(&body, "\ttrailing = append(trailing, %s...)\n", p.param())
			case p.optional:
				fmt.Fprintf(&body, "\tif %s != \"\" {\n\t\ttrailing = append(trailing, %s)\n\t}\n", p.param(), p.param())
			default:
				fmt.Fprintf(&body, "\ttrailing = append(trailing, %s)\n", p.param())
			}
		}
		if c.output != nil {
			fmt.Fprintf(&body, "\tvar out %s\n\treturn out, c.answer(&out, args, trailing)\n}\n", goContractType(c.output))
		} else {
			body.WriteString("\treturn c.perform(args, trailing)\n}\n")
		}
	}
	var b strings.Builder
	b.WriteString("// Code generated by `make contracts` from core/. DO NOT EDIT.\n\npackage cli\n\nimport (\n")
	if strings.Contains(body.String(), "strconv.") {
		b.WriteString("\t\"strconv\"\n\n")
	}
	b.WriteString("\t\"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract\"\n)\n")
	b.WriteString(body.String())
	return format.Source([]byte(b.String()))
}

func goFlagType(f flagDoc) string {
	switch {
	case f.Type == "bool":
		return "bool"
	case f.Type == "int":
		return "*int"
	case repeated(f):
		return "[]string"
	}
	return "string"
}

func goContractType(t reflect.Type) string {
	if t.Kind() == reflect.Slice {
		return "[]" + goContractType(t.Elem())
	}
	return "contract." + componentName(t)
}

var swiftKeywords = []string{
	"Any", "Self", "Type", "as", "associatedtype", "break", "case", "catch", "class", "continue", "default", "defer",
	"do", "else", "enum", "extension", "fallthrough", "false", "fileprivate", "for", "func", "guard", "if", "import",
	"in", "init", "inout", "internal", "is", "let", "nil", "open", "operator", "private", "protocol", "public",
	"repeat", "rethrows", "return", "self", "static", "struct", "subscript", "super", "switch", "throw", "throws",
	"true", "try", "typealias", "var", "where", "while",
}

func swiftName(id string) string {
	if slices.Contains(swiftKeywords, id) {
		return "`" + id + "`"
	}
	return id
}

func swiftClient(ref reference, outputs map[string]any) ([]byte, error) {
	cmds, err := clientCommands(ref, outputs)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString("// swift-format-ignore-file\n// Code generated by `make contracts` from core/. DO NOT EDIT.\n\nimport Foundation\n\nextension CLI {")
	for _, c := range cmds {
		var params []string
		for i, p := range c.positionals {
			label := ""
			if i == 0 {
				label = "_ "
			}
			n := swiftName(p.param())
			switch {
			case p.variadic:
				params = append(params, label+n+": [String] = []")
			case p.optional:
				params = append(params, label+n+": String? = nil")
			default:
				params = append(params, label+n+": String")
			}
		}
		for _, f := range c.flags {
			n := swiftName(camel(strings.TrimPrefix(f.Name, "--"), false))
			switch {
			case f.Type == "bool":
				params = append(params, n+": Bool = false")
			case f.Type == "int":
				params = append(params, n+": Int? = nil")
			case repeated(f):
				params = append(params, n+": [String] = []")
			default:
				params = append(params, n+": String? = nil")
			}
		}
		result := "Failure?"
		if c.output != nil {
			result = "Result<" + swiftType(c.output) + ", Failure>"
		}
		fmt.Fprintf(&b, "\n    public func %s(%s) -> %s {\n", swiftName(camel(strings.Join(c.words, " "), false)), strings.Join(params, ", "), result)
		fmt.Fprintf(&b, "        var arguments: [String] = [%s]\n", quoted(c.words))
		for _, f := range c.flags {
			n := swiftName(camel(strings.TrimPrefix(f.Name, "--"), false))
			switch {
			case f.Type == "bool":
				fmt.Fprintf(&b, "        if %s { arguments.append(%q) }\n", n, f.Name)
			case f.Type == "int":
				fmt.Fprintf(&b, "        if let value = %s { arguments += [%q, String(value)] }\n", n, f.Name)
			case repeated(f):
				fmt.Fprintf(&b, "        for value in %s { arguments += [%q, value] }\n", n, f.Name)
			default:
				fmt.Fprintf(&b, "        if let value = %s { arguments += [%q, value] }\n", n, f.Name)
			}
		}
		b.WriteString("        var trailing: [String] = []\n")
		for _, p := range c.positionals {
			n := swiftName(p.param())
			switch {
			case p.variadic:
				fmt.Fprintf(&b, "        trailing += %s\n", n)
			case p.optional:
				fmt.Fprintf(&b, "        if let value = %s { trailing.append(value) }\n", n)
			default:
				fmt.Fprintf(&b, "        trailing.append(%s)\n", n)
			}
		}
		switch {
		case c.output == nil:
			b.WriteString("        return perform(arguments, trailing: trailing)\n")
		case c.output.Kind() == reflect.Slice:
			fmt.Fprintf(&b, "        return callEach(%s.self, arguments, trailing: trailing)\n", swiftType(c.output.Elem()))
		default:
			fmt.Fprintf(&b, "        return call(%s.self, arguments, trailing: trailing)\n", swiftType(c.output))
		}
		b.WriteString("    }\n")
	}
	b.WriteString("}\n")
	return []byte(b.String()), nil
}

func swiftType(t reflect.Type) string {
	if t.Kind() == reflect.Slice {
		return "[" + swiftType(t.Elem()) + "]"
	}
	return "Components.Schemas." + componentName(t)
}
