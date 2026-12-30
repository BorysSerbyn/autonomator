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

type overAnAPI = func(name string, to api.Connection, e llm.Env) llm.Backend

var backends = struct {
	named     map[string]func(llm.Env) llm.Backend
	overAnAPI overAnAPI
}{
	named: map[string]func(llm.Env) llm.Backend{
		claudecode.Name: claudecode.New,
		codex.Name:      codex.New,
	},
	overAnAPI: api.New,
}

func OverAnAPI(name string, to api.Connection, e llm.Env) llm.Backend {
	return backends.overAnAPI(name, to, e)
}

func Names() []string {
	out := make([]string, 0, len(backends.named))
	for name := range backends.named {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func Get(name string, e llm.Env) (llm.Backend, bool) {
	newBackend, ok := backends.named[name]
	if !ok {
		return nil, false
	}
	return newBackend(e), true
}

func All(e llm.Env) []llm.Backend {
	out := []llm.Backend{}
	for _, name := range Names() {
		out = append(out, backends.named[name](e))
	}
	return out
}

type Connected struct {
	Name, CLI, Note string
	Already         bool
}

func ConnectMCP(ctx context.Context, to []llm.Backend, want llm.MCPRegistration) ([]Connected, error) {
	out := []Connected{}
	var errs []error
	for _, b := range to {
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

func ReplaceAPIsForTests(over overAnAPI) (undo func()) {
	orig := backends.overAnAPI
	backends.overAnAPI = over
	return func() { backends.overAnAPI = orig }
}

func ReplaceForTests(name string, newBackend func(llm.Env) llm.Backend) (undo func()) {
	orig, had := backends.named[name]
	backends.named[name] = newBackend
	return func() {
		if had {
			backends.named[name] = orig
		} else {
			delete(backends.named, name)
		}
	}
}
