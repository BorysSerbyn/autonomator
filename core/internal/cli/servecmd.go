package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

var servedOS = prompts.Platform

type (
	hooksShown   func(*cobra.Command) shownAs[engine.HookFacts, views.HookView]
	streamsShown func(*cobra.Command) shownAs[engine.StreamFacts, views.StreamView]
)

func newServeCmd(hooks hooksShown, streams streamsShown) *cobra.Command {
	var readOnly bool
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve this core to another over stdio: what `ssh <host> " + product.Command + " serve` runs",
		Long: "A session for another core: it sends hello, then runs the commands it's asked for (status, lists, runs, " +
			"pausing, logs) as the CLI would with --json, and sends status, notifications and pings as they come. " +
			"--read-only runs only status and the list and show commands, without a run's tool calls, log or files.",
		Args: cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			config, err := configPath(cmd)
			if err != nil {
				return err
			}
			ignoreBrokenPipes()
			k := keyOf(readOnly, os.Getenv("SSH_ORIGINAL_COMMAND"))
			return serveSession(cmd.Context(), cmd.Root(), exe, config, cmd.InOrStdin(), cmd.OutOrStdout(), client, k, hooks(cmd), streams(cmd))
		}),
	}
	cmd.Flags().BoolVar(&readOnly, "read-only", false, "run only status and the list and show commands")
	return cmd
}

type sessionKey struct{ readOnly, keyReadOnly bool }

func keyOf(readOnly bool, asked string) sessionKey {
	forced := asked != ""
	return sessionKey{
		readOnly:    readOnly || forced && slices.Contains(strings.Fields(asked), "--read-only"),
		keyReadOnly: forced && readOnly,
	}
}

func serveSession(ctx context.Context, root *cobra.Command, exe, config string, in io.Reader, out io.Writer, client *engine.Client, k sessionKey, hooks shownAs[engine.HookFacts, views.HookView], streams shownAs[engine.StreamFacts, views.StreamView]) error {
	running, err := sysenv.RunningProgram()
	if err != nil {
		return err
	}
	readOnly := k.readOnly
	commands := servedKeys(root, readOnly)
	tools, err := serveTools(root, commands)
	if err != nil {
		return err
	}
	var files []string
	for _, c := range ServedCommands(root) {
		if c.File {
			files = append(files, c.Key)
		}
	}
	srv := remote.Server{
		Executable: invokedAs(os.Args[0], exe), Running: running, OS: servedOS(), In: in, Out: out, ReadOnly: readOnly, ReadOnlyKey: k.keyReadOnly,
		Commands: commands, FileCommands: files,
		Poll: time.Second, Ping: 15 * time.Second,
		Status: followed(ctx, func(ctx context.Context, each func(*runstatus.Status)) {
			_ = sysenv.Every(ctx, time.Second, func(time.Time) error {
				_ = client.WatchStatus(ctx, engine.StatusQuery{Own: true, Detail: runstatus.DetailAll}, func(s *engine.StatusFacts) {
					each(views.StatusAt(s, runstatus.DetailAll, views.HowDrawn{}))
				})
				return nil
			})
		}),
		Automations:   followedRows(ctx, client.WatchHooks, hooks),
		Streams:       followedRows(ctx, client.WatchStreams, streams),
		Notifications: followed(ctx, client.WatchOwnNotifications),
		LastChange:    followed(ctx, client.WatchLastChange),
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
			for _, f := range []string{"json", "local", ifTrustedName} {
				if t.cmd.Flags().Lookup(f) != nil {
					extra = append(extra, "--"+f)
				}
			}
			cmd, err := t.command(ctx, exe, config, args, extra...)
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

func followed[V any](ctx context.Context, follow func(context.Context, func(V))) <-chan V {
	each := make(chan V)
	go follow(ctx, func(is V) {
		select {
		case each <- is:
		case <-ctx.Done():
		}
	})
	return each
}

func followedRows[F, T any](ctx context.Context, watch watchesRows[F], shown shownAs[F, T]) <-chan json.RawMessage {
	return followed(ctx, func(ctx context.Context, each func(json.RawMessage)) {
		shown.each(ctx, watch, runstatus.Whose{Own: true}, func(rows []T) {
			if raw, err := json.Marshal(rows); err == nil {
				each(raw)
			}
		})
	})
}

func serveTools(root *cobra.Command, commands []string) (map[string]cliTool, error) {
	tools := map[string]cliTool{}
	for _, key := range commands {
		c, _, err := root.Find(strings.Fields(key))
		if err != nil || commandKey(c) != key {
			return nil, fmt.Errorf("serve: no command %q", key)
		}
		tools[key] = newTool(c, false)
	}
	return tools, nil
}

func ServedArgs(root *cobra.Command) (map[string]any, error) {
	tools, err := serveTools(root, servedKeys(root, false))
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for key, t := range tools {
		schema := t.schema()
		props := schema["properties"].(map[string]any)
		for _, f := range []string{"remote", "local", ifTrustedName} {
			delete(props, toolName(f))
		}
		for _, a := range t.args {
			props[a.prop] = map[string]any{"type": "string", "description": "argument " + a.use}
		}
		schema["additionalProperties"] = false
		out[key] = schema
	}
	return out, nil
}

func ifTrustedFlag(cmd *cobra.Command, v *bool) {
	cmd.Flags().BoolVar(v, ifTrustedName, false, "refuse unless it's trusted")
	_ = cmd.Flags().MarkHidden(ifTrustedName)
	hideFromTools(cmd, ifTrustedName)
}

const ifTrustedName = "if-trusted"

func invokedAs(arg0, exe string) string {
	if path, err := exec.LookPath(arg0); err == nil {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
	}
	return exe
}

type ServedCommand struct {
	Key            string
	ReadOnly, File bool
}

func ServedCommands(root *cobra.Command) []ServedCommand {
	var out []ServedCommand
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden {
				continue
			}
			if ro := sub.Annotations[annServedRO] != ""; ro || sub.Annotations[annServed] != "" {
				out = append(out, ServedCommand{Key: commandKey(sub), ReadOnly: ro, File: sub.Annotations[annFileOut] != ""})
			}
			walk(sub)
		}
	}
	walk(root)
	return out
}

func servedKeys(root *cobra.Command, readOnly bool) []string {
	var keys []string
	for _, c := range ServedCommands(root) {
		if c.ReadOnly || !readOnly {
			keys = append(keys, c.Key)
		}
	}
	return keys
}
