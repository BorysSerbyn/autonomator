package llm

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

// MCPServer is a stdio MCP server as an agent CLI runs it.
type MCPServer struct {
	Command string
	Args    []string
}

// MCPServeCommand is what an agent CLI runs to start the app's MCP server:
// the app's command by a path that survives updates (the link the installer
// puts in ~/.local/bin, else the command on PATH, else this binary).
func MCPServeCommand() ([]string, error) {
	cli := ""
	if home, err := os.UserHomeDir(); err == nil {
		if p := filepath.Join(home, ".local", "bin", product.Command); IsFile(p) {
			cli = p
		}
	}
	if cli == "" {
		if p, err := exec.LookPath(product.Command); err == nil {
			cli, _ = filepath.Abs(p)
		}
	}
	if cli == "" {
		p, err := os.Executable()
		if err != nil {
			return nil, err
		}
		cli = p
	}
	return []string{cli, "mcp", "serve"}, nil
}

// MCPConfig is where an agent CLI keeps its MCP servers, and the app's
// server in it, registered as Name (the app's command).
type MCPConfig struct {
	Name string
	// CLI is the agent CLI in words ("Claude Code"), Command its command.
	CLI, Command string
	// Missing says what not having the app's server means; Lists what
	// having it does, in every folder; Note what connecting it does.
	Missing, Lists, Note string
	// Server reads the app's server; ok is false when there's none.
	Server func(ctx context.Context) (s MCPServer, ok bool, err error)
	// Remove and Add take the app's server out, and put it in, run by command.
	Remove func(ctx context.Context) error
	Add    func(ctx context.Context, command []string) error
	// Cache, for a CLI whose servers are read by running it, keeps Check's
	// answer a minute for the CLI at Path (run status asks every pass).
	Cache *Cache
	Path  string
}

// Problem says why the CLI doesn't have the app's MCP server, "" when it
// has: none is registered, or one whose command is gone.
func (c MCPConfig) Problem(ctx context.Context) (string, error) {
	s, ok, err := c.Server(ctx)
	if err != nil {
		return "", err
	}
	return c.problem(s, ok), nil
}

// Check is Problem as setup asks it: kept a minute in Cache, when there's
// one, and then servers that can't be read are the problem, said.
func (c MCPConfig) Check(ctx context.Context) (string, error) {
	if c.Cache == nil {
		return c.Problem(ctx)
	}
	problem, err := c.Cache.Get(c.Path, func() (string, error) { return c.Problem(ctx) })
	if err != nil {
		problem = "can't tell whether " + c.CLI + " has " + c.Name + "'s MCP server: " + err.Error()
	}
	return problem, nil
}

func (c MCPConfig) problem(s MCPServer, ok bool) string {
	switch {
	case !ok:
		return c.CLI + " doesn't have " + c.Name + "'s MCP server, so " + c.Missing
	case s.Command != "" && filepath.IsAbs(s.Command) && !IsFile(s.Command):
		return c.CLI + "'s " + c.Name + " MCP server runs " + s.Command + ", which isn't there anymore"
	}
	return ""
}

// Connect gives the CLI the app's MCP server, run by command: one whose
// command is gone is replaced; already is true when it had it. What Cache
// kept is forgotten.
func (c MCPConfig) Connect(ctx context.Context, command []string) (already bool, err error) {
	if c.Cache != nil {
		defer c.Cache.Forget()
	}
	s, there, err := c.Server(ctx)
	if err != nil || c.problem(s, there) == "" {
		return err == nil, err
	}
	if there {
		if err := c.Remove(ctx); err != nil {
			return false, err
		}
	}
	if err := c.Add(ctx, command); err != nil {
		return false, err
	}
	if problem, err := c.Problem(ctx); err != nil {
		return false, err
	} else if problem != "" {
		return false, errors.New(c.Command + " mcp add didn't register it: " + problem)
	}
	return false, nil
}

// IsFile is whether p is a file.
func IsFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}
