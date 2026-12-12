package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/loginitems"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func installerArgs() []string {
	if product.Server() {
		return []string{"--server"}
	}
	return nil
}

func SecretStore(configPath string) secrets.Store {
	if product.Server() {
		return secrets.InFile(LayoutOf(configPath).secretsFile())
	}
	return secrets.Default(product.KeychainService())
}

func LoginItemLabels() map[string]string {
	labels := loginitems.Labels()
	if product.Server() {
		delete(labels, "ui")
	}
	return labels
}

func loginArgs(name string) []string {
	if product.Server() {
		return []string{"auth", "login", name}
	}
	return []string{"auth", "login", name, "--browser"}
}

func loginCommand(name string) string {
	return product.Command + " " + strings.Join(loginArgs(name), " ")
}

func loginHow() string {
	if product.Server() {
		return "It runs in this terminal: it asks for a key, or prints an address to open in a browser on any machine."
	}
	return "It opens the browser."
}

func (a *App) SecretsProblems() []problem.Problem {
	if !product.Server() {
		return nil
	}
	var out []problem.Problem
	for _, c := range []struct {
		path string
		mode fs.FileMode
	}{{a.Layout.Data(), 0o700}, {a.Layout.secretsFile(), 0o600}} {
		info, err := os.Stat(c.path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			out = append(out, problem.Problem{What: err.Error()})
		case info.Mode().Perm()&^c.mode != 0:
			out = append(out, problem.Problem{
				What: fmt.Sprintf("%s is open to others (mode %04o; it should be %04o)", c.path, info.Mode().Perm(), c.mode),
				Fix:  fmt.Sprintf("chmod %o '%s'", c.mode, c.path),
			})
		}
	}
	return out
}
