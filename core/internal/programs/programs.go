package programs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/names"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

var envRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type Program struct {
	Name         string
	Dir, Path    string
	Executable   string
	Description  string
	Args         []string
	Writes       bool
	Secrets      []Secret
	Dependencies []pluginapi.Dependency
	StopGrace    time.Duration
	Source       string
}

type Secret struct {
	Name   string `yaml:"name" json:"name"`
	Env    string `yaml:"env,omitempty" json:"env"`
	Prompt string `yaml:"prompt,omitempty" json:"prompt,omitempty"`
}

type Field struct {
	Name, Type, Description string
}

var Fields = []Field{
	{"executable", "path", "Required. The executable, relative to this file's folder (or absolute). It's copied when it's added."},
	{"writes", "bool", "Required. Whether it can change anything. A dry run passes --dry-run to one that writes, and runs one that doesn't as it is."},
	{"description", "string", "What it does, in a line."},
	{"name", "string", "Its name; when given, it must be the name it's added as."},
	{"args", "list", "Arguments passed on every run."},
	{"stop-grace", "duration", "How long it has to end cleanly once asked to stop (SIGTERM; " +
		"CTRL_BREAK on Windows) before it's killed: 5s unless given, at most 10m."},
	{"secrets", "list", "Secrets it's given as environment variables: name, and optionally env and prompt."},
	{"permissions", "list", "What the OS must allow it before it can work (" + strings.Join(permissions.Names(), ", ") + "). " +
		"While one isn't granted it doesn't run, and says so."},
	{"needs", "list", "The apps it needs running (their names, as `apps list` has them): each is opened " +
		"with its start script before it runs, and kept open while it's on."},
	{"holds", "list", "The apps it holds closed while it runs (their names, as `apps list` has them): " +
		"each is quit with its stop script first, and opened again afterwards if it was running and nothing else still holds it."},
}

func FieldsWithout(names ...string) []Field {
	return slices.DeleteFunc(slices.Clone(Fields), func(f Field) bool { return slices.Contains(names, f.Name) })
}

var (
	EachRunField = Field{"each-run", "enum", "supersedes-previous (the default: a run that works makes earlier failures irrelevant) " +
		"or stands-alone (each run's result is its own: one that didn't succeed is a gap until caught up or dismissed)."}
	CatchUpWindowField = Field{"catch-up-window", "duration", "How far back an occurrence without a successful run is a gap (stands-alone; default 14d)."}
)

const (
	DefaultStopGrace = 5 * time.Second
	MaxStopGrace     = 10 * time.Minute
)

func CheckValues(file string, defs []settings.Setting) error {
	for _, def := range defs {
		if def.Default == nil {
			continue
		}
		if _, err := def.Normalize(def.Default); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	return nil
}

func CheckName(what, name, source string) error {
	if !names.Valid(name) {
		return fmt.Errorf("%q can't name %s: lowercase letters, digits and dashes", name, what)
	}
	if strings.TrimSpace(source) == "" {
		return errors.New("the description file is empty")
	}
	return nil
}

type File struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Executable  string   `yaml:"executable"`
	Args        []string `yaml:"args"`
	Secrets     []Secret `yaml:"secrets"`
	StopGrace   string   `yaml:"stop-grace"`
	Declared    `yaml:",inline"`
}

type Declared struct {
	Permissions []string `yaml:"permissions"`
	Needs       []string `yaml:"needs"`
	Holds       []string `yaml:"holds"`
}

func (d Declared) Rows(file string) ([]pluginapi.Dependency, error) {
	granted, err := permissions.Check(file, d.Permissions)
	if err != nil {
		return nil, err
	}
	out := pluginapi.Permissions(granted)
	for _, key := range []struct {
		name string
		apps []string
		off  bool
	}{{"needs", d.Needs, false}, {"holds", d.Holds, true}} {
		for _, app := range key.apps {
			switch {
			case !names.Valid(app):
				return nil, fmt.Errorf("%s: %s %q: an app's name is lowercase letters, digits and dashes", file, key.name, app)
			case slices.ContainsFunc(out, func(o pluginapi.Dependency) bool { return o.App == app && o.TurnedOff == key.off }):
				return nil, fmt.Errorf("%s: %s %s twice", file, key.name, app)
			case slices.ContainsFunc(out, func(o pluginapi.Dependency) bool { return o.App == app }):
				return nil, fmt.Errorf("%s: both needs and holds %s: an app it holds closed can't be running for it", file, app)
			}
			row := pluginapi.App(app)
			if key.off {
				row = row.Off()
			}
			out = append(out, row)
		}
	}
	return out, nil
}

func Build(name, file string, f File, writes *bool, source string) (Program, error) {
	switch {
	case f.Name != "" && f.Name != name:
		return Program{}, fmt.Errorf("%s names it %q, not %q", file, f.Name, name)
	case strings.TrimSpace(f.Executable) == "":
		return Program{}, fmt.Errorf("%s: executable is required (the program's file, relative to %s)", file, file)
	case filepath.Base(f.Executable) == file:
		return Program{}, fmt.Errorf("%s: the executable can't be called %s", file, file)
	case writes == nil:
		return Program{}, fmt.Errorf("%s: writes is required: true when it can change anything, else false", file)
	}
	p := Program{Name: name, Description: f.Description, Args: f.Args, Writes: *writes, Source: source}
	var err error
	if p.Secrets, err = CheckSecrets(file, f.Secrets); err != nil {
		return Program{}, err
	}
	if p.Dependencies, err = f.Rows(file); err != nil {
		return Program{}, err
	}
	if p.StopGrace, err = stopGrace(file, f.StopGrace); err != nil {
		return Program{}, err
	}
	return p, nil
}

func stopGrace(file, s string) (time.Duration, error) {
	if s == "" {
		return DefaultStopGrace, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 || d > MaxStopGrace {
		return 0, fmt.Errorf("%s: stop-grace %q: a duration up to 10m, like 30s", file, s)
	}
	return d, nil
}

func CheckSecrets(file string, in []Secret) ([]Secret, error) {
	var out []Secret
	seen := map[string]bool{}
	for _, s := range in {
		if !names.Valid(s.Name) {
			return nil, fmt.Errorf("%s: secret %q: names are lowercase letters, digits and dashes", file, s.Name)
		}
		if s.Env == "" {
			s.Env = strings.ToUpper(strings.ReplaceAll(s.Name, "-", "_"))
		}
		if !envRE.MatchString(s.Env) {
			return nil, fmt.Errorf("%s: secret %s: env %q isn't an environment variable's name", file, s.Name, s.Env)
		}
		if seen[s.Name] || seen["env "+s.Env] {
			return nil, fmt.Errorf("%s: secret %s is declared twice", file, s.Name)
		}
		seen[s.Name], seen["env "+s.Env] = true, true
		out = append(out, s)
	}
	return out, nil
}

func executableOf(source string) string {
	var f struct {
		Executable string `yaml:"executable"`
	}
	_ = yaml.Unmarshal([]byte(source), &f)
	return f.Executable
}

func Locate(p Program, dir, file string) (Program, error) {
	p.Dir, p.Path = dir, filepath.Join(dir, file)
	p.Executable = filepath.Join(dir, filepath.Base(executableOf(p.Source)))
	if info, err := os.Stat(p.Executable); err != nil || !info.Mode().IsRegular() {
		return Program{}, fmt.Errorf("its executable %s is missing: add it again", p.Executable)
	}
	return p, nil
}

func ExecutableBeside(descPath, source string) string { return Beside(descPath, executableOf(source)) }

func Beside(descPath, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(filepath.Dir(descPath), path)
}

func Checksum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func ChecksumText(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func copyFile(from, to string, perm os.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
