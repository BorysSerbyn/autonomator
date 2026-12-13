package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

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
			out = append(out, problem.Problem{What: said.So("text", err.Error())})
		case info.Mode().Perm()&^c.mode != 0:
			out = append(out, problem.Problem{
				What: said.So("open-to-others", c.path, fmt.Sprintf("%04o", info.Mode().Perm()), fmt.Sprintf("%04o", c.mode)),
				Fix:  said.So("cmd-chmod", fmt.Sprintf("%o", c.mode), c.path),
			})
		}
	}
	return out
}
