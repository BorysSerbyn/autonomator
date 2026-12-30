package programs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/names"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

var envRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type Program struct {
	Executable   string
	Checksum     string
	Args         []string
	Writes       bool
	Secrets      []Secret
	Dependencies []Dependency
	StopGrace    time.Duration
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
	{"datasets", "list", "The datasets it reads or writes (their names, as `datasets list` has them), with the `datasets files` " +
		"commands: while one can't be used, it doesn't run."},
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

type Dependency struct {
	App, Permission, Dataset string
	TurnedOff                bool
}

type Keys struct {
	Executable string   `yaml:"executable"`
	Args       []string `yaml:"args"`
	Secrets    []Secret `yaml:"secrets"`
	StopGrace  string   `yaml:"stop-grace"`
	Declared   `yaml:",inline"`
}

type Declared struct {
	Permissions []string `yaml:"permissions"`
	Needs       []string `yaml:"needs"`
	Holds       []string `yaml:"holds"`
	Datasets    []string `yaml:"datasets"`
}

func (d Declared) Rows(file string) ([]Dependency, error) {
	granted, err := permissions.Check(file, d.Permissions)
	if err != nil {
		return nil, err
	}
	var out []Dependency
	for _, p := range granted {
		out = append(out, Dependency{Permission: p})
	}
	for _, key := range []struct {
		name string
		apps []string
		off  bool
	}{{"needs", d.Needs, false}, {"holds", d.Holds, true}} {
		for _, app := range key.apps {
			switch {
			case !names.Valid(app):
				return nil, fmt.Errorf("%s: %s %q: an app's name is lowercase letters, digits and dashes", file, key.name, app)
			case slices.ContainsFunc(out, func(o Dependency) bool { return o.App == app && o.TurnedOff == key.off }):
				return nil, fmt.Errorf("%s: %s %s twice", file, key.name, app)
			case slices.ContainsFunc(out, func(o Dependency) bool { return o.App == app }):
				return nil, fmt.Errorf("%s: both needs and holds %s: an app it holds closed can't be running for it", file, app)
			}
			out = append(out, Dependency{App: app, TurnedOff: key.off})
		}
	}
	for _, name := range d.Datasets {
		out = append(out, Dependency{Dataset: name})
	}
	return out, installation.CheckUsed(file, "datasets", "a dataset", d.Datasets)
}

func Build(file string, f Keys, writes *bool) (Program, error) {
	switch {
	case strings.TrimSpace(f.Executable) == "":
		return Program{}, fmt.Errorf("%s: executable is required (the program's file, relative to %s)", file, file)
	case filepath.Base(f.Executable) == file:
		return Program{}, fmt.Errorf("%s: the executable can't be called %s", file, file)
	case writes == nil:
		return Program{}, fmt.Errorf("%s: writes is required: true when it can change anything, else false", file)
	}
	p := Program{Executable: f.Executable, Args: f.Args, Writes: *writes}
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

func (p Program) In(dir, from string) (Program, error) {
	name := filepath.Base(p.Executable)
	p.Executable = filepath.Join(dir, name)
	var err error
	if p.Checksum, err = Checksum(filepath.Join(from, name)); err != nil {
		return Program{}, Unread("executable", p.Executable, err)
	}
	return p, nil
}

func Beside(descPath, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(filepath.Dir(descPath), path)
}

func Checksum(path string) (string, error) {
	if info, err := os.Stat(path); err != nil {
		return "", err
	} else if !info.Mode().IsRegular() {
		return "", &fs.PathError{Op: "read", Path: path, Err: fs.ErrInvalid}
	}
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
