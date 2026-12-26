package remote

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

type Definition struct {
	installation.File
	Address
}

type Address struct {
	Destination string `yaml:"destination"`
	Command     string `yaml:"command"`
}

type fileKeys struct {
	installation.Keys `yaml:",inline"`
	Address           `yaml:",inline"`
}

const ext = ".yaml"

func Dir(dataDir string) string { return filepath.Join(dataDir, "remotes") }

func Path(dir, name string) string { return filepath.Join(dir, name+ext) }

func Names(dir string) ([]string, error) {
	files, err := programs.Files(dir)
	var out []string
	for _, f := range files {
		if name, ok := strings.CutSuffix(f, ext); ok {
			out = append(out, name)
		}
	}
	return out, err
}

func OnDisk(dir, name string) (string, error) { return programs.OnDisk(Path(dir, name)) }

func ReadIn(dir, name string) (Definition, error) {
	raw, err := os.ReadFile(Path(dir, name))
	if err != nil {
		return Definition{}, err
	}
	return Parse(name, Path(dir, name), string(raw))
}

func Parse(name, path, source string) (Definition, error) {
	var f fileKeys
	file, err := installation.Describe("a remote", name, path, source, &f, &f.Keys)
	if err != nil {
		return Definition{}, err
	}
	if f.Command == "" {
		f.Command = product.Command
	}
	return Definition{file, f.Address}, Validate(name, f.Address)
}

const shellRuns = "'`\";&<>|(){}"

func Validate(name string, a Address) error {
	switch {
	case !names.Valid(name):
		return fmt.Errorf("%q can't name a remote: lowercase letters, digits and dashes", name)
	case a.Destination == "" || strings.HasPrefix(a.Destination, "-") || strings.ContainsAny(a.Destination, shellRuns) ||
		strings.IndexFunc(a.Destination, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) }) >= 0:
		return errors.New("destination is what ssh connects to (user@host, or a host from your SSH config)")
	case strings.TrimSpace(a.Command) == "":
		return errors.New("command is the app's command there")
	}
	return nil
}

func Write(dir, name string, a Address) error {
	if err := Validate(name, a); err != nil {
		return err
	}
	path := Path(dir, name)
	was, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	text, err := yamlfile.Edited(was, a.in)
	if err == nil {
		_, err = Parse(name, path, string(text))
	}
	if err != nil {
		if text, err = yamlfile.Edited(nil, a.in); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return atomicfile.Write(path, text)
}

func (a Address) in(file *yaml.Node) error {
	var destination, command yaml.Node
	destination.SetString(a.Destination)
	command.SetString(a.Command)
	yamlfile.Set(file, "destination", &destination)
	if a.Command == product.Command {
		yamlfile.Delete(file, "command")
	} else {
		yamlfile.Set(file, "command", &command)
	}
	return nil
}

func Delete(dir, name string) error { return os.Remove(Path(dir, name)) }
