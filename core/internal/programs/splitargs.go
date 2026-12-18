package programs

import "strings"

func SplitArgs(s string) []string {
	var out []string
	var arg strings.Builder
	started, quote := false, rune(0)
	for _, c := range s {
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
			arg.WriteRune(c)
		case c == '"' || c == '\'':
			quote, started = c, true
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if started {
				out = append(out, arg.String())
				arg.Reset()
				started = false
			}
		default:
			arg.WriteRune(c)
			started = true
		}
	}
	if started {
		out = append(out, arg.String())
	}
	return out
}
