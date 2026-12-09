// Package clitest is what the agent CLI backends' tests share.
package clitest

// ArgValue is the value after flag in args.
func ArgValue(args []string, flag string) (string, bool) {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

// FruitSchema is an output schema: a fruit, and its letters.
var FruitSchema = map[string]any{
	"type":       "object",
	"properties": map[string]any{"fruit": map[string]any{"type": "string"}, "letters": map[string]any{"type": "integer"}},
	"required":   []any{"fruit", "letters"},
}
