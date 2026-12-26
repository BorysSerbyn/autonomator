package config

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/names"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

type Config struct {
	MCPServers map[string]Server
	Accounts   map[string]string
	Former     []FormerSection
}

type Account struct {
	Of string `yaml:"of"`
}

type file struct {
	MCPServers map[string]Server    `yaml:"mcpServers"`
	Accounts   map[string]Account   `yaml:"accounts"`
	Settings   yaml.Node            `yaml:"settings"`
	Former     map[string]yaml.Node `yaml:",inline"`
}

type FormerSection struct{ Key, Now string }

var formerSections = []FormerSection{
	{Key: "remotes", Now: "remotes/<name>.yaml"},
}

type Server struct {
	mcp.ServerSpec `yaml:",inline"`
	Permissions    []string `yaml:"permissions,omitempty"`
}

func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, product.Folder, "config.yaml"), nil
}

func Load(path string, read func(path string) ([]byte, error)) (Config, error) {
	cfg := Config{MCPServers: map[string]Server{}, Accounts: map[string]string{}}
	raw, err := read(path)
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
		var err error
		s.Permissions, err = permissions.Check(fmt.Sprintf("config mcpServers.%s", name), s.Permissions)
		errs = append(errs, err)
		cfg.MCPServers[name] = s
	}
	for name, acct := range f.Accounts {
		switch {
		case !names.Valid(name):
			errs = append(errs, fmt.Errorf("config accounts.%s: names are lowercase letters, digits and dashes", name))
		case acct.Of == "":
			errs = append(errs, fmt.Errorf("config accounts.%s: of: names the plugin it's an account of", name))
		case hasKey(f.MCPServers, name):
			errs = append(errs, fmt.Errorf("config accounts.%s clashes with mcpServers.%s; use another name", name, name))
		}
		cfg.Accounts[name] = acct.Of
	}
	for _, former := range formerSections {
		if _, there := f.Former[former.Key]; there {
			cfg.Former = append(cfg.Former, former)
			delete(f.Former, former.Key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(f.Former)) {
		errs = append(errs, fmt.Errorf("config %s: there's no section %q", path, key))
	}
	return cfg, errors.Join(append(errs, cfg.Validate())...)
}

func (c Config) Validate() error {
	var errs []error
	for name, s := range c.MCPServers {
		errs = append(errs, ValidateServer(name, s.ServerSpec))
	}
	return errors.Join(errs...)
}

func hasKey[V any](m map[string]V, k string) bool {
	_, ok := m[k]
	return ok
}

const (
	serversKey  = "mcpServers"
	accountsKey = "accounts"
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
