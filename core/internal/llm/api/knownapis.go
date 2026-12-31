package api

import (
	"embed"
	"io/fs"
	"slices"
	"strings"
)

type Installer struct{ Command, Name, Site string }

type KnownAPI struct {
	Name, Connection   string
	Title, Pitch       string
	Server, URL, Model string
	Gets               string
	About, Install     string
	With               Installer
	App                fs.FS
	Context            int
}

func (k KnownAPI) Needs() (app string) {
	if k.App == nil {
		return ""
	}
	return k.Server
}

func (k KnownAPI) Scripts() (names []string) {
	files, _ := fs.Glob(k.App, "*")
	return slices.DeleteFunc(files, func(name string) bool { return name == "app.yaml" })
}

func (k KnownAPI) Script(name string) string {
	text, _ := fs.ReadFile(k.App, name)
	return string(text)
}

var KnownAPIs = append([]KnownAPI{
	{Name: "Anthropic's API", Title: "Anthropic's API", Pitch: "Claude models, paid per token.", Connection: Anthropic, URL: AnthropicURL},
	{Name: "Ollama on this machine", Title: "Ollama", Pitch: "Models of your own, on this computer.", Connection: Ollama, Server: "Ollama", URL: OllamaURL, Gets: "ollama pull"},
}, onThisMachine()...)

func NotHere(name string) (title string) {
	if name != Apple || slices.ContainsFunc(KnownAPIs, func(k KnownAPI) bool { return k.Connection == Apple }) {
		return ""
	}
	return appleTitle
}

const (
	appleTitle  = "Apple Intelligence"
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
	return k.servedBy(c.App) || onItsOwn(k.URL) == onItsOwn(c.URL) || Protocol(k.URL) == AnthropicProtocol && Protocol(c.URL) == AnthropicProtocol
}

func GetsAModel(c Connection) string {
	for _, k := range KnownAPIs {
		if k.Gets != "" && k.Is(c) {
			return k.Gets
		}
	}
	return ""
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

func runsOn(c Connection) string {
	if c.URL == "" {
		return ""
	}
	if k, known := ServedBy(c.App); known {
		return k.Name
	}
	on := OpenAICompat{BaseURL: c.URL}.Host()
	if Protocol(c.URL) == AnthropicProtocol {
		on = "Anthropic's API, paid per token"
	}
	if c.Model == "" {
		return on
	}
	if Protocol(c.URL) == AnthropicProtocol {
		return c.Model + " on " + on
	}
	return c.Model + " at " + on
}

func knownContext(url, model string) int {
	for _, k := range KnownAPIs {
		if k.Model != "" && k.Model == model && onThisComputer(k.URL) == onThisComputer(url) {
			return k.Context
		}
	}
	return 0
}
