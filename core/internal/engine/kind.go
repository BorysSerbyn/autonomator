package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/loginitems"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

// Server is whether this is a server install (install.env's INSTALL_KIND).
func Server() bool {
	templates, err := TemplatesDir()
	if err != nil {
		return false
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(templates), "install.env"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "INSTALL_KIND="); ok {
			return strings.Trim(v, `"'`) == "server"
		}
	}
	return false
}

func installerArgs() []string {
	if Server() {
		return []string{"--server"}
	}
	return nil
}

// SecretStore is where the app keeps its secrets: a file on a server, else the OS's store.
func SecretStore(configPath string) secrets.Store {
	if Server() {
		return secrets.InFile(LayoutOf(configPath).secretsFile())
	}
	return secrets.Default(product.KeychainService())
}

// LoginItemLabels are the login items this install has: a server's scheduler only.
func LoginItemLabels() map[string]string {
	labels := loginitems.Labels()
	if Server() {
		delete(labels, "ui")
	}
	return labels
}

func loginCommand(name string) string {
	if Server() {
		return product.Command + " auth login " + name
	}
	return product.Command + " auth login " + name + " --browser"
}

func loginHow() string {
	if Server() {
		return "It runs in this terminal: it asks for a key, or prints an address to open in a browser on any machine."
	}
	return "It opens the browser."
}

// SecretsProblems are a server's secrets file and data folder open to others.
func (a *App) SecretsProblems() []Problem {
	if !Server() {
		return nil
	}
	var out []Problem
	for _, c := range []struct {
		path string
		mode fs.FileMode
	}{{a.Layout.Data(), 0o700}, {a.Layout.secretsFile(), 0o600}} {
		info, err := os.Stat(c.path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			out = append(out, Problem{Text: err.Error()})
		case info.Mode().Perm()&^c.mode != 0:
			out = append(out, Problem{
				Text: fmt.Sprintf("%s is open to others (mode %04o; it should be %04o)", c.path, info.Mode().Perm(), c.mode),
				Fix:  fmt.Sprintf("chmod %o '%s'", c.mode, c.path),
			})
		}
	}
	return out
}
