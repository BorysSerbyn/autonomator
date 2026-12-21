package plugins

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const File = "plugin.yaml"

type Manifest struct {
	Description string            `yaml:"description" guide:"What the server is for, shown by plugins list."`
	Command     string            `yaml:"command" guide:"Required. The command that starts the server (stdio). A relative path (./server) resolves inside the folder; otherwise an absolute path, or a command on PATH such as python3 or npx."`
	Args        []string          `yaml:"args" guide:"The command's arguments."`
	Env         map[string]string `yaml:"env" guide:"Its environment, NAME: value. A value may reference a secret as {key}, which auth login <name> asks for."`
	Pairing     string            `yaml:"pairing" guide:"For a server that issues its own credential on first contact (an approval dialog, then a key shown once): what to do to approve it. auth login then starts the server first, shows this, and asks for the credential, which must be a secret its env references."`
	Permissions []string          `yaml:"permissions" guide:"What the OS must allow the server before its tools can work (see Permissions below). {Titles} that use it need them too: while one isn't granted, they don't run."`
}

func ReadManifest(dir string) (Manifest, error) {
	var f Manifest
	raw, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		return Manifest{}, fmt.Errorf("a plugin folder needs a %s (command, args, env, description): %w", File, err)
	}
	if err := yamlfile.DecodeStrict(raw, &f); err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", File, err)
	}
	if f.Command == "" {
		return Manifest{}, fmt.Errorf("%s: command is required", File)
	}
	if f.Permissions, err = permissions.Check(File, f.Permissions); err != nil {
		return Manifest{}, err
	}
	if c := f.Command; !filepath.IsAbs(c) && strings.ContainsAny(c, PathSeparators) && !InsideDir(".", c) {
		return Manifest{}, fmt.Errorf("%s: command %q points outside the folder", File, c)
	}
	return f, nil
}
