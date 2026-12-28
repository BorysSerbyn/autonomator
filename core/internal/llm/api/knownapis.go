package api

import (
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type KnownAPI struct {
	Name, App, URL, Model string
	Start                 [][]string
	About                 string
}

var KnownAPIs = append([]KnownAPI{
	{Name: "Anthropic's API", URL: AnthropicURL},
	{Name: "Ollama on this machine", App: "Ollama", URL: settings.OllamaURL},
}, onThisOS...)

func Note(url string) string {
	var names []string
	for _, k := range KnownAPIs {
		if k.URL == url {
			names = append(names, k.Name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return " (" + strings.Join(names, ", or ") + ")"
}

func appsAt(url string) string {
	var apps []string
	for _, k := range KnownAPIs {
		if k.App != "" && k.URL == url {
			apps = append(apps, k.App)
		}
	}
	return strings.Join(apps, " or ")
}
