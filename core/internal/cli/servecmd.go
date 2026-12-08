package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
)

var servedOS = routines.Platform

func newServeCmd() *cobra.Command {
	var readOnly bool
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve this core to another over stdio: what `ssh <host> " + product.Command + " serve` runs",
		Long: "A session for another core: it sends hello, then runs the commands it's asked for (status, lists, runs, " +
			"pausing, logs) as the CLI would with --json, and sends status, notifications and pings as they come. " +
			"--read-only runs only status and the list and show commands, without a run's tool calls, log or files.",
		Args: cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			s := &autonomatorServer{root: cmd.Root(), exe: exe, configPath: a.Layout.Config()}
			ignoreBrokenPipes()
			return s.serve(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), a.Layout, readOnly)
		}),
	}
	cmd.Flags().BoolVar(&readOnly, "read-only", false, "run only status and the list and show commands")
	return cmd
}

func (s *autonomatorServer) serve(ctx context.Context, in io.Reader, out io.Writer, l engine.Layout, readOnly bool) error {
	tools, err := s.serveTools(remote.Commands(readOnly))
	if err != nil {
		return err
	}
	srv := remote.Server{
		Executable: invokedAs(os.Args[0], s.exe), OS: servedOS(), In: in, Out: out, RunStatus: l.RunStatus(), Notifications: l.Notifications(), ReadOnly: readOnly,
		Poll: time.Second, Ping: 15 * time.Second,
		Run: func(ctx context.Context, command string, args map[string]any, extra []string) (remote.Ran, error) {
			t := tools[command]
			if err := t.checkArgs(args); err != nil {
				return remote.Ran{}, err
			}
			for _, a := range t.args {
				if v, _ := args[a.prop].(string); strings.Contains(v, ":") {
					return remote.Ran{}, fmt.Errorf("%s: serve acts on this core only, never on its remotes", v)
				}
			}
			if _, ok := args["remote"]; ok {
				return remote.Ran{}, errors.New("serve acts on this core only, never on its remotes")
			}
			for _, f := range []string{"local", ifTrustedName} {
				if t.cmd.Flags().Lookup(f) != nil {
					extra = append(extra, "--"+f)
				}
			}
			cmd, err := s.command(ctx, t, args, extra...)
			if err != nil {
				return remote.Ran{}, err
			}
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err = cmd.Run()
			var exit *exec.ExitError
			if err != nil && !errors.As(err, &exit) {
				return remote.Ran{}, err
			}
			return remote.Ran{Stdout: stdout.Bytes(), Stderr: stderr.String(), ExitCode: cmd.ProcessState.ExitCode()}, nil
		},
	}
	return srv.Serve(ctx)
}

var servedDryRun = map[string]string{"run": "dry-run"}

func servedTool(c *cobra.Command) cliTool {
	key := commandKey(c)
	forced := servedDryRun[key]
	return newTool(c, key, key, isReadOnly(c) || forced != "", forced, forced, false)
}

func (s *autonomatorServer) serveTools(commands []string) (map[string]cliTool, error) {
	tools := map[string]cliTool{}
	for _, key := range commands {
		c, _, err := s.root.Find(strings.Fields(key))
		if err != nil || commandKey(c) != key {
			return nil, fmt.Errorf("serve: no command %q", key)
		}
		tools[key] = servedTool(c)
	}
	return tools, nil
}

// ServedArgs are the args a request gives each command serve runs, as JSON
// Schemas: its MCP tool's input, less the flags serve sets or refuses.
func ServedArgs(root *cobra.Command) (map[string]any, error) {
	tools, err := (&autonomatorServer{root: root}).serveTools(remote.Commands(false))
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for key, t := range tools {
		schema := maps.Clone(t.tool.InputSchema.(map[string]any))
		props := maps.Clone(schema["properties"].(map[string]any))
		for _, f := range []string{"remote", "local", ifTrustedName} {
			delete(props, toolName(f))
		}
		schema["properties"] = props
		out[key] = schema
	}
	return out, nil
}

func invokedAs(arg0, exe string) string {
	if path, err := exec.LookPath(arg0); err == nil {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
	}
	return exe
}
