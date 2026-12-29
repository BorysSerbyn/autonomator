package api

import (
	"embed"
	"io/fs"
	"slices"
	"strings"
)

type KnownAPI struct {
	Name, Connection   string
	Server, URL, Model string
	About, Install     string
	App                fs.FS
	Context            int
}

func (k KnownAPI) Needs() (app string) {
	if k.App == nil {
		return ""
	}
	return k.Server
}

var KnownAPIs = append([]KnownAPI{
	{Name: "Anthropic's API", Connection: "anthropic", URL: AnthropicURL},
	{Name: "Ollama on this machine", Connection: "ollama", Server: "Ollama", URL: OllamaURL},
}, onThisMachine()...)

const (
	ApfelServer = "apfel"
	ApfelURL    = "http://localhost:11535/v1"
	appleModel  = "apple-foundationmodel"
)

//go:embed apfel
var apfel embed.FS

func Apfel() fs.FS {
	folder, _ := fs.Sub(apfel, ApfelServer)
	return folder
}

func (k KnownAPI) Fields() map[string]string {
	fields := map[string]string{URLField: k.URL}
	for name, value := range map[string]string{ModelField: k.Model, AppField: k.Needs()} {
		if value != "" {
			fields[name] = value
		}
	}
	return fields
}

func ToStartFrom() []KnownAPI {
	ready := slices.DeleteFunc(slices.Clone(KnownAPIs), func(k KnownAPI) bool { return k.App != nil })
	return append(ready, KnownAPI{Name: "Another OpenAI-compatible server, by its URL", Connection: "custom"})
}

func Named(url string) string {
	names := []string{}
	for _, k := range knownAt(url) {
		names = append(names, k.Name)
	}
	switch {
	case url == "":
		return "A model API, whose URL isn't set yet"
	case len(names) == 0:
		return "The model API at " + url
	}
	return strings.Join(names, ", or ")
}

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
	for _, k := range KnownAPIs {
		if k.Model != "" && k.Model == model && onThisComputer(k.URL) == onThisComputer(url) {
			return k.Context
		}
	}
	return 0
}
