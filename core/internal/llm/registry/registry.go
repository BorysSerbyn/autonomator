// Package registry is the model backends by llm.backend value. Adding one
// (another agent CLI, a package beside internal/llm/claudecode) is one entry
// here plus its value in the setting's enum (a test keeps the two in sync).
package registry

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/codex"
)

var backends = map[string]func(llm.Env) llm.Backend{
	api.APIBackend:  api.New,
	claudecode.Name: claudecode.New,
	codex.Name:      codex.New,
	llm.NoBackend:   llm.NewNone,
}

// Names are the backends' llm.backend values, sorted.
func Names() []string {
	out := make([]string, 0, len(backends))
	for name := range backends {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// Get is the backend named name, on e.
func Get(name string, e llm.Env) (llm.Backend, bool) {
	newBackend, ok := backends[name]
	if !ok {
		return nil, false
	}
	return newBackend(e), true
}

// All are the backends, on e, in Names' order.
func All(e llm.Env) []llm.Backend {
	out := []llm.Backend{}
	for _, name := range Names() {
		b, _ := Get(name, e)
		out = append(out, b)
	}
	return out
}

// Select is the backend the llm.backend setting chooses, on e.
func Select(e llm.Env) (llm.Backend, error) {
	vals, err := e.Settings()
	if err != nil {
		return nil, err
	}
	name := vals.String("llm.backend")
	b, ok := Get(name, e)
	if !ok {
		return nil, fmt.Errorf("unknown llm.backend %q", name)
	}
	return b, nil
}

// Key is the key a sign-in name names that no backend's Keys has (the api
// backend's former names).
func Key(name string) (llm.Key, bool) { return api.KeyNamed(name) }

// Connected is an agent CLI that has the app's MCP server, by its backend's
// name; Already is true when it had it.
type Connected struct {
	Name    string
	Already bool
}

// ConnectMCP gives every agent CLI installed the app's MCP server, run by
// command.
func ConnectMCP(ctx context.Context, e llm.Env, command []string) ([]Connected, error) {
	out := []Connected{}
	var errs []error
	for _, b := range All(e) {
		already, ok, err := b.ConnectMCP(ctx, command)
		switch {
		case err != nil:
			errs = append(errs, err)
		case ok:
			out = append(out, Connected{Name: b.Name(), Already: already})
		}
	}
	if len(errs) > 0 {
		return out, errors.Join(errs...)
	}
	if len(out) == 0 {
		return out, errors.New("neither Claude Code (`claude`) nor Codex (`codex`) is installed, or a version the app works with: install one, then try again")
	}
	return out, nil
}

// ReplaceForTests makes name's backend newBackend's until undo.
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
