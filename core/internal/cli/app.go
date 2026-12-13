package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

var secretStore = engine.SecretStore

type pluginsKey struct{}

func withPlugins(ctx context.Context, ps []pluginapi.Plugin) context.Context {
	return context.WithValue(ctx, pluginsKey{}, ps)
}

func pluginsFrom(ctx context.Context) []pluginapi.Plugin {
	ps, _ := ctx.Value(pluginsKey{}).([]pluginapi.Plugin)
	return ps
}

func configPath(cmd *cobra.Command) (string, error) {
	if path, _ := cmd.Flags().GetString("config"); path != "" {
		return path, nil
	}
	return config.DefaultPath()
}

func loadApp(cmd *cobra.Command) (*engine.App, error) {
	path, err := configPath(cmd)
	if err != nil {
		return nil, err
	}
	return engine.Load(path, pluginsFrom(cmd.Context()), secretStore(path))
}

func loadAppForEdit(cmd *cobra.Command) (a *engine.App, unlock func(), err error) {
	path, err := configPath(cmd)
	if err != nil {
		return nil, nil, err
	}
	return engine.LoadForEdit(path, pluginsFrom(cmd.Context()), secretStore(path))
}

func withApp(run func(cmd *cobra.Command, a *engine.App, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		a, err := loadApp(cmd)
		if err != nil {
			return err
		}
		warnLeft(cmd, a)
		return run(cmd, a, args)
	}
}

func withAppForEdit(run func(cmd *cobra.Command, a *engine.App, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		a, unlock, err := loadAppForEdit(cmd)
		if err != nil {
			return err
		}
		defer unlock()
		warnLeft(cmd, a)
		return run(cmd, a, args)
	}
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func warnLeft(cmd *cobra.Command, a *engine.App) {
	for _, left := range a.Layout.LeftAsIs() {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s (`%s doctor` lists it)\n", left, product.Command)
	}
}
