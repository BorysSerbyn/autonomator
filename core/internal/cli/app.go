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
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

var secretStore = engine.SecretStore

func withUsedApp(ctx context.Context) context.Context {
	return context.WithValue(ctx, usedKey{}, &usedApp{})
}

type usedKey struct{}

type usedApp struct{ a *engine.App }

func used(cmd *cobra.Command) *usedApp {
	u, _ := cmd.Context().Value(usedKey{}).(*usedApp)
	if u == nil {
		return &usedApp{}
	}
	return u
}

func (u *usedApp) take() *engine.App {
	a := u.a
	u.a = nil
	return a
}

func secretsOf(cmd *cobra.Command, path string) secrets.Store {
	if cmd.Annotations[annLasting] != "" {
		return secretStore(path)
	}
	return secrets.Remember(secretStore(path))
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
	return engine.Load(path, secretsOf(cmd, path))
}

func withApp(run func(cmd *cobra.Command, a *engine.App, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		a, err := loadApp(cmd)
		if err != nil {
			return err
		}
		used(cmd).a = a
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
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s (`%s status` lists it)\n", left, product.Command)
	}
}
