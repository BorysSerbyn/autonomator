package config

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/BorysSerbyn/autonomator/core/internal/names"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

type Config struct {
	Remotes map[string]RemoteCore
	Former  []FormerSection
}

type RemoteCore struct {
	Destination string `yaml:"destination"`
	Command     string `yaml:"command,omitempty"`
}

type file struct {
	Remotes  map[string]RemoteCore `yaml:"remotes"`
	Settings yaml.Node             `yaml:"settings"`
	Former   map[string]yaml.Node  `yaml:",inline"`
}

type FormerSection struct{ Key, Now string }

var formerSections = []FormerSection{
	{Key: "mcpServers", Now: "plugins/<name>/plugin.yaml"},
	{Key: "accounts", Now: "plugins/<name>/plugin.yaml, with accountOf"},
}

func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, product.Folder, "config.yaml"), nil
}

func Load(path string, read func(path string) ([]byte, error)) (Config, error) {
	cfg := Config{Remotes: map[string]RemoteCore{}}
	raw, err := read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	var f file
	if err := yamlfile.DecodeStrict(raw, &f); err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	var errs []error
	for _, former := range formerSections {
		if _, there := f.Former[former.Key]; there {
			cfg.Former = append(cfg.Former, former)
			delete(f.Former, former.Key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(f.Former)) {
		errs = append(errs, fmt.Errorf("config %s: there's no section %q", path, key))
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
	return cfg, errors.Join(errs...)
}

const remotesKey = "remotes"

func ValidateRemote(name string, r RemoteCore) error {
	switch {
	case !names.Valid(name):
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
