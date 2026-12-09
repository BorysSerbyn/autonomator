package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type Config struct {
	MCPServers  map[string]pluginapi.ServerSpec
	Permissions map[string][]string
	Plugins     map[string]yaml.Node
	Accounts    map[string]string
	Remotes     map[string]RemoteCore
}

type RemoteCore struct {
	Destination string `yaml:"destination"`
	Command     string `yaml:"command,omitempty"`
}

type Account struct {
	Of string `yaml:"of"`
}

type file struct {
	MCPServers map[string]Server     `yaml:"mcpServers"`
	Plugins    map[string]yaml.Node  `yaml:"plugins"`
	Accounts   map[string]Account    `yaml:"accounts"`
	Remotes    map[string]RemoteCore `yaml:"remotes"`
	Settings   yaml.Node             `yaml:"settings"`
}

type Server struct {
	pluginapi.ServerSpec `yaml:",inline"`
	Permissions          []string `yaml:"permissions,omitempty"`
}

func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, product.Folder, "config.yaml"), nil
}

func Load(path string, base map[string]pluginapi.ServerSpec) (Config, error) {
	cfg := Config{MCPServers: map[string]pluginapi.ServerSpec{}, Permissions: map[string][]string{}, Plugins: map[string]yaml.Node{}, Accounts: map[string]string{}, Remotes: map[string]RemoteCore{}}
	for name, s := range base {
		cfg.MCPServers[name] = s
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, cfg.Validate()
	}
	if err != nil {
		return cfg, err
	}
	var f file
	if err := yamlfile.DecodeStrict(raw, &f); err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	var errs []error
	for name, s := range f.MCPServers {
		cfg.MCPServers[name] = s.ServerSpec
		perms, err := permissions.Check(fmt.Sprintf("config mcpServers.%s", name), s.Permissions)
		errs = append(errs, err)
		cfg.Permissions[name] = perms
	}
	for name, n := range f.Plugins {
		cfg.Plugins[name] = n
	}
	for name, acct := range f.Accounts {
		switch {
		case !ValidName(name):
			errs = append(errs, fmt.Errorf("config accounts.%s: names are lowercase letters, digits and dashes", name))
		case acct.Of == "":
			errs = append(errs, fmt.Errorf("config accounts.%s: of: names the plugin it's an account of", name))
		case hasKey(f.MCPServers, name):
			errs = append(errs, fmt.Errorf("config accounts.%s clashes with mcpServers.%s; use another name", name, name))
		}
		cfg.Accounts[name] = acct.Of
	}
	for name, r := range f.Remotes {
		if r.Command == "" {
			r.Command = product.Command
		}
		if err := ValidateRemote(name, r); err != nil {
			errs = append(errs, err)
			continue
		}
		cfg.Remotes[name] = r
	}
	return cfg, errors.Join(append(errs, cfg.Validate())...)
}

func (c Config) Validate() error {
	var errs []error
	for name, s := range c.MCPServers {
		errs = append(errs, ValidateServer(name, s))
	}
	return errors.Join(errs...)
}

func (c Config) DecodePlugin(name string, v any) error {
	n, ok := c.Plugins[name]
	if !ok {
		return nil
	}
	if err := yamlfile.DecodeStrict(&n, v); err != nil {
		return fmt.Errorf("config plugins.%s: %w", name, err)
	}
	return nil
}

func hasKey[V any](m map[string]V, k string) bool {
	_, ok := m[k]
	return ok
}

const (
	serversKey  = "mcpServers"
	accountsKey = "accounts"
	remotesKey  = "remotes"
)

func SetAccount(path, name, of string) error {
	return yamlfile.EditSection(path, accountsKey, func(section *yaml.Node) error {
		var val yaml.Node
		if err := val.Encode(Account{Of: of}); err != nil {
			return err
		}
		yamlfile.Set(section, name, &val)
		return nil
	})
}

func RemoveAccount(path, name string) (bool, error) {
	removed := false
	err := yamlfile.EditSection(path, accountsKey, func(section *yaml.Node) error {
		removed = yamlfile.Delete(section, name)
		return nil
	})
	return removed, err
}

func ValidateRemote(name string, r RemoteCore) error {
	switch {
	case !ValidName(name):
		return fmt.Errorf("config remotes.%s: names are lowercase letters, digits and dashes", name)
	case r.Destination == "" || strings.HasPrefix(r.Destination, "-") ||
		strings.IndexFunc(r.Destination, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) }) >= 0:
		return fmt.Errorf("config remotes.%s: destination is what ssh connects to (user@host, or a host from your SSH config)", name)
	case strings.TrimSpace(r.Command) == "":
		return fmt.Errorf("config remotes.%s: command is the app's command there", name)
	}
	return nil
}

func SetRemote(path, name string, r RemoteCore) error {
	if err := ValidateRemote(name, r); err != nil {
		return err
	}
	if r.Command == product.Command {
		r.Command = ""
	}
	return yamlfile.EditSection(path, remotesKey, func(section *yaml.Node) error {
		var val yaml.Node
		if err := val.Encode(r); err != nil {
			return err
		}
		yamlfile.Set(section, name, &val)
		return nil
	})
}

func RemoveRemote(path, name string) (bool, error) {
	removed := false
	err := yamlfile.EditSection(path, remotesKey, func(section *yaml.Node) error {
		removed = yamlfile.Delete(section, name)
		return nil
	})
	return removed, err
}

func SetServer(path, name string, s Server) error {
	if err := ValidateServer(name, s.ServerSpec); err != nil {
		return err
	}
	var err error
	if s.Permissions, err = permissions.Check("permissions", s.Permissions); err != nil {
		return err
	}
	return yamlfile.EditSection(path, serversKey, func(section *yaml.Node) error {
		var val yaml.Node
		if err := val.Encode(s); err != nil {
			return err
		}
		yamlfile.Set(section, name, &val)
		return nil
	})
}

func RemoveServer(path, name string) (bool, error) {
	removed := false
	err := yamlfile.EditSection(path, serversKey, func(section *yaml.Node) error {
		removed = yamlfile.Delete(section, name)
		return nil
	})
	return removed, err
}
