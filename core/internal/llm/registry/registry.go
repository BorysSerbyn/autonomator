package registry

import (
	"context"
	"errors"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/codex"
)

var backends = map[string]func(llm.Env) llm.Backend{
	claudecode.Name: claudecode.New,
	codex.Name:      codex.New,
	llm.NoBackend:   llm.NewNone,
	"":              llm.NewNotChosen,
}

var overAnAPI = api.New

func OverAnAPI(name string, to api.Connection, e llm.Env) llm.Backend { return overAnAPI(name, to, e) }

func Names() []string {
	out := make([]string, 0, len(backends))
	for name := range backends {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func Get(name string, e llm.Env) (llm.Backend, bool) {
	newBackend, ok := backends[name]
	if !ok {
		return nil, false
	}
	return newBackend(e), true
}

func All(e llm.Env) []llm.Backend {
	out := []llm.Backend{}
	for _, name := range Names() {
		out = append(out, backends[name](e))
	}
	return out
}

type Connected struct {
	Name, CLI, Note string
	Already         bool
}

func ConnectMCP(ctx context.Context, e llm.Env, want llm.MCPRegistration) ([]Connected, error) {
	out := []Connected{}
	var errs []error
	for _, b := range All(e) {
		c, ok := b.MCP()
		if !ok {
			continue
		}
		already, err := c.Connect(ctx, want)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, Connected{Name: b.Name(), CLI: c.CLI, Note: c.Note, Already: already})
	}
	if len(errs) > 0 {
		return out, errors.Join(errs...)
	}
	if len(out) == 0 {
		return out, errors.New("neither Claude Code (`claude`) nor Codex (`codex`) is installed, or a version the app works with: install one, then try again")
	}
	return out, nil
}

func ReplaceAPIsForTests(over func(name string, to api.Connection, e llm.Env) llm.Backend) (undo func()) {
	orig := overAnAPI
	overAnAPI = over
	return func() { overAnAPI = orig }
}

func ReplaceForTests(name string, newBackend func(llm.Env) llm.Backend) (undo func()) {
	orig, had := backends[name]
	backends[name] = newBackend
	return func() {
		if had {
			backends[name] = orig
		} else {
			delete(backends, name)
		}
	}
}
