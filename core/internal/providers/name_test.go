package providers

import "testing"

func TestAProviderIsNamedAfterItsServer(t *testing.T) {
	for server, want := range map[string]string{
		"https://api.anthropic.com": "anthropic",
		"http://localhost:11434/v1": "ollama",
		"https://api.openai.com/v1": "openai",
		"https://api.deepseek.com":  "deepseek",
		"http://127.0.0.1:9/v1":     "127-0-0-1",
		"http://desk.local:8080/v1": "desk",
		"https://api.codex.com/v1":  "codex-api",
		"localhost:11434":           "custom",
		"":                          "custom",
	} {
		got := NameFor(server)
		if got != want || Nameable(got) != nil {
			t.Errorf("%q: %q (%v), want %q", server, got, Nameable(got), want)
		}
	}
}
