package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const PluginFile = "plugin.yaml"

type PluginFileKeys struct {
	Description string            `yaml:"description" guide:"What the server is for, shown by plugins list."`
	Command     string            `yaml:"command" guide:"Required. The command that starts the server (stdio). A relative path (./server) resolves inside the folder; otherwise an absolute path, or a command on PATH such as python3 or npx."`
	Args        []string          `yaml:"args" guide:"The command's arguments."`
	Env         map[string]string `yaml:"env" guide:"Its environment, NAME: value. A value may reference a secret as {key}, which auth login <name> asks for."`
	Pairing     string            `yaml:"pairing" guide:"For a server that issues its own credential on first contact (an approval dialog, then a key shown once): what to do to approve it. auth login then starts the server first, shows this, and asks for the credential, which must be a secret its env references."`
	Permissions []string          `yaml:"permissions" guide:"What the OS must allow the server before its tools can work (see Permissions below). {ClockTitles} that use it need them too: while one isn't granted, they don't run."`
}

func ReadPlugin(dir string) (plugins.Manifest, error) {
	var f PluginFileKeys
	raw, err := os.ReadFile(filepath.Join(dir, PluginFile))
	if err != nil {
		return plugins.Manifest{}, fmt.Errorf("a plugin folder needs a %s (command, args, env, description): %w", PluginFile, err)
	}
	if err := yamlfile.DecodeStrict(raw, &f); err != nil {
		return plugins.Manifest{}, fmt.Errorf("%s: %w", PluginFile, err)
	}
	if f.Command == "" {
		return plugins.Manifest{}, fmt.Errorf("%s: command is required", PluginFile)
	}
	if f.Permissions, err = permissions.Check(PluginFile, f.Permissions); err != nil {
		return plugins.Manifest{}, err
	}
	if c := f.Command; !filepath.IsAbs(c) && strings.ContainsAny(c, plugins.PathSeparators) && !plugins.InsideDir(".", c) {
		return plugins.Manifest{}, fmt.Errorf("%s: command %q points outside the folder", PluginFile, c)
	}
	return plugins.Manifest(f), nil
}
