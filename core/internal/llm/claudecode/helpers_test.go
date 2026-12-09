package claudecode

// argValue, hasArg and fruitSchema are the llm package's test helpers, for this package's tests.
func argValue(args []string, flag string) (string, bool) {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

func hasArg(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

var fruitSchema = map[string]any{
	"type":       "object",
	"properties": map[string]any{"fruit": map[string]any{"type": "string"}, "letters": map[string]any{"type": "integer"}},
	"required":   []any{"fruit", "letters"},
}
