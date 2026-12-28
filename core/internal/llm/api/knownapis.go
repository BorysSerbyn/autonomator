package api

import (
	"io/fs"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type KnownAPI struct {
	Name, Server, URL, Model string
	About, Install           string
	App                      fs.FS
	Context                  int
}

func (k KnownAPI) Needs() (app string) {
	if k.App == nil {
		return ""
	}
	return k.Server
}

var KnownAPIs = append([]KnownAPI{
	{Name: "Anthropic's API", URL: AnthropicURL},
	{Name: "Ollama on this machine", Server: "Ollama", URL: settings.OllamaURL},
}, onThisMachine()...)

func knownAt(url string) (known []KnownAPI) {
	url = strings.TrimSuffix(strings.Replace(url, "://127.0.0.1", "://localhost", 1), "/")
	for _, k := range KnownAPIs {
		if k.URL == url {
			known = append(known, k)
		}
	}
	return known
}

func knownContext(url, model string) int {
	for _, k := range knownAt(url) {
		if k.Model != "" && k.Model == model {
			return k.Context
		}
	}
	return 0
}

func Note(url string) string {
	var names []string
	for _, k := range knownAt(url) {
		names = append(names, k.Name)
	}
	if len(names) == 0 {
		return ""
	}
	return " (" + strings.Join(names, ", or ") + ")"
}
