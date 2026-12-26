package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

var secretStore = engine.SecretStore

func configPath(cmd *cobra.Command) (string, error) {
	if path, _ := cmd.Flags().GetString("config"); path != "" {
		return path, nil
	}
	return config.DefaultPath()
}

func layoutOf(cmd *cobra.Command) (engine.Layout, error) {
	path, err := configPath(cmd)
	return engine.LayoutOf(path), err
}

func commandsOwn(l engine.Layout) *engine.CommandsOwn {
	return engine.NewCommandsOwn(l, secretStore(l.Config()))
}

type command[A any] = func(cmd *cobra.Command, with A, args []string) error

func withClient(run command[*engine.Client]) func(*cobra.Command, []string) error {
	return given(engine.NewClient, run)
}

func withLayout(run command[engine.Layout]) func(*cobra.Command, []string) error {
	return given(func(l engine.Layout) engine.Layout { return l }, run)
}

func withCommandsOwn(run command[*engine.CommandsOwn]) func(*cobra.Command, []string) error {
	return given(commandsOwn, run)
}

func given[A any](of func(engine.Layout) A, run command[A]) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		l, err := layoutOf(cmd)
		if err != nil {
			return err
		}
		warnLeft(cmd, l)
		return run(cmd, of(l), args)
	}
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func warnLeft(cmd *cobra.Command, l engine.Layout) {
	for _, left := range l.LeftAsIs() {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s (`%s status` lists it)\n", left, product.Command)
	}
}
