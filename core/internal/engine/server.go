package engine

import (
	"errors"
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
	l := LayoutOf(configPath)
	return l.secretStore(l.AtUsualPath())
}

func (l Layout) secretStore(atUsualPath bool) secrets.Store {
	switch {
	case product.Server():
		return secrets.InFile(l.secretsFile())
	case atUsualPath:
		return secrets.Default(product.KeychainService())
	}
	return secrets.Default(product.KeychainService() + " " + l.absolute())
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
			out = append(out, problem.Problem{What: said.T(err.Error()), Severity: problem.Error})
		case info.Mode().Perm()&^c.mode != 0:
			out = append(out, problem.Problem{
				Severity: problem.Error,
				What:     said.F("%s is open to others (mode %04o; it should be %04o)", c.path, info.Mode().Perm(), c.mode),
				Fix:      said.F("chmod %o '%s'", c.mode, c.path),
			})
		}
	}
	return out
}
