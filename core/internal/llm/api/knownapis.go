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

func (k KnownAPI) Is(c Connection) bool {
	return k.servedBy(c.App) || onItsOwn(k.URL) == onItsOwn(c.URL)
}

func (k KnownAPI) servedBy(app string) bool { return app != "" && app == k.Needs() }

func onItsOwn(server string) string {
	return strings.TrimSuffix(strings.Replace(server, "://127.0.0.1", "://localhost", 1), "/")
}

func ServedBy(app string) (KnownAPI, bool) {
	i := slices.IndexFunc(KnownAPIs, func(k KnownAPI) bool { return k.servedBy(app) })
	if i < 0 {
		return KnownAPI{}, false
	}
	return KnownAPIs[i], true
}

func Named(c Connection) string {
	if c.URL == "" {
		return "A model API, whose URL isn't set yet"
	}
	if k, known := ServedBy(c.App); known {
		return k.Name
	}
	for _, k := range KnownAPIs {
		if k.Is(c) {
			return k.Name
		}
	}
	return "The model API at " + c.URL
}

func knownContext(url, model string) int {
	for _, k := range KnownAPIs {
		if k.Model != "" && k.Model == model && onThisComputer(k.URL) == onThisComputer(url) {
			return k.Context
		}
	}
	return 0
}
