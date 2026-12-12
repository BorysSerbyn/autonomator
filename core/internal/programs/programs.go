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

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const DescriptionFile = "program.yaml"

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

var envRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type Program struct {
	Name        string
	Dir, Path   string
	Executable  string
	Description string
	Args        []string
	Writes      bool
	Secrets     []Secret
	Permissions []string
	Apps        []App
	StopGrace   time.Duration
	File        map[string]any
	Source      string
	Kind        string
}

type App struct {
	Name string
	Off  bool
}

const (
	KindProgram = "program"
	KindHook    = "hook"
	KindStream  = "stream"
)

func (p Program) Key(field string) string {
	prefix := "routines."
	if p.Kind != KindProgram {
		prefix = p.Kind + "s."
	}
	return prefix + p.Name + "." + field
}

type Secret struct {
	Name   string `yaml:"name" json:"name"`
	Env    string `yaml:"env,omitempty" json:"env"`
	Prompt string `yaml:"prompt,omitempty" json:"prompt,omitempty"`
}

type file struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Executable  string   `yaml:"executable"`
	Args        []string `yaml:"args"`
	Writes      *bool    `yaml:"writes"`
	Schedule    *string  `yaml:"schedule"`
	Staleness   *string  `yaml:"staleness"`
	Timeout     *string  `yaml:"timeout"`
	EachRun     *string  `yaml:"each-run"`
	CatchUp     *string  `yaml:"catch-up-window"`
	Secrets     []Secret `yaml:"secrets"`
	Permissions []string `yaml:"permissions"`
	Needs       []string `yaml:"needs"`
	Holds       []string `yaml:"holds"`
	StopGrace   string   `yaml:"stop-grace"`
}

type Field struct {
	Name, Type, Description string
}

var Fields = []Field{
	{"executable", "path", "Required. The executable, relative to this file's folder (or absolute). It's copied when the program is added."},
	{"writes", "bool", "Required. Whether it can change anything. A dry run passes --dry-run to one that writes, and runs one that doesn't as it is."},
	{"description", "string", "What it does, in a line."},
	{"name", "string", "Its name; when given, it must be the name it's added as."},
	{"args", "list", "Arguments passed on every run."},
	{"schedule", "cron", "When it runs (local time); left out, only by hand."},
	{"staleness", "duration", "How late a missed run may still run (needs schedule)."},
	{"timeout", "duration", "How long a run may take before it's stopped."},
	StopGraceField,
	EachRunField, CatchUpWindowField,
	{"secrets", "list", "Secrets it's given as environment variables: name, and optionally env and prompt."},
	PermissionsField, NeedsField, HoldsField,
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

var StopGraceField = Field{"stop-grace", "duration", "How long it has to end cleanly once asked to stop (SIGTERM; " +
	"CTRL_BREAK on Windows) before it's killed: 5s unless given, at most 10m."}

var NeedsField = Field{"needs", "list", "The apps it needs running (their names, as `apps list` has them): each is opened " +
	"with its start script before it runs, and kept open while it's on."}

var HoldsField = Field{"holds", "list", "The apps it holds closed while it runs (their names, as `apps list` has them): " +
	"each is quit with its stop script first, and opened again afterwards if it was running and nothing else still holds it."}

var PermissionsField = Field{"permissions", "list", "What the OS must allow it before it can work (" + strings.Join(permissions.Names(), ", ") + "). " +
	"While one isn't granted it doesn't run, and says so."}

func (p Program) Settings() []settings.Setting {
	switch p.Kind {
	case KindHook:
		return settings.HookSettings(p.Name, p.File, false)
	case KindStream:
		return settings.StreamSettings(p.Name)
	}
	return settings.RoutineSettingsOf(p.Name, p.File, settings.ProgramFields)
}

func (p Program) Scheduled() bool { _, ok := p.File["schedule"]; return ok }

func ValidName(name string) bool { return nameRE.MatchString(name) }

func Parse(name, source string) (Program, error) {
	if err := CheckName("a program", name, source); err != nil {
		return Program{}, err
	}
	var f file
	if err := yamlfile.DecodeStrict([]byte(source), &f); err != nil {
		return Program{}, fmt.Errorf("%s: %w", DescriptionFile, err)
	}
	switch {
	case f.Name != "" && f.Name != name:
		return Program{}, fmt.Errorf("%s names it %q, not %q", DescriptionFile, f.Name, name)
	case f.Staleness != nil && f.Schedule == nil:
		return Program{}, fmt.Errorf("%s: staleness needs schedule", DescriptionFile)
	}
	settingsOf := map[string]any{}
	for k, v := range map[string]*string{"schedule": f.Schedule, "staleness": f.Staleness, "timeout": f.Timeout,
		"each-run": f.EachRun, "catch-up-window": f.CatchUp} {
		if v != nil {
			settingsOf[k] = *v
		}
	}
	return Build(name, DescriptionFile, Spec{
		Description: f.Description, Executable: f.Executable, Args: f.Args, Writes: f.Writes,
		Secrets: f.Secrets, Permissions: f.Permissions, Needs: f.Needs, Holds: f.Holds, StopGrace: f.StopGrace, File: settingsOf, Source: source, Kind: KindProgram,
	})
}

func CheckName(what, name, source string) error {
	if !nameRE.MatchString(name) {
		return fmt.Errorf("%q can't name %s: lowercase letters, digits and dashes", name, what)
	}
	if strings.TrimSpace(source) == "" {
		return errors.New("the description file is empty")
	}
	return nil
}

type Spec struct {
	Description string
	Executable  string
	Args        []string
	Writes      *bool
	Secrets     []Secret
	Permissions []string
	Needs       []string
	Holds       []string
	StopGrace   string
	File        map[string]any
	Source      string
	Kind        string
}

func Build(name, file string, s Spec) (Program, error) {
	switch {
	case strings.TrimSpace(s.Executable) == "":
		return Program{}, fmt.Errorf("%s: executable is required (the program's file, relative to %s)", file, file)
	case filepath.Base(s.Executable) == file:
		return Program{}, fmt.Errorf("%s: the executable can't be called %s", file, file)
	case s.Writes == nil:
		return Program{}, fmt.Errorf("%s: writes is required: true when it can change anything, else false", file)
	}
	p := Program{Name: name, Description: s.Description, Args: s.Args, Writes: *s.Writes, Source: s.Source, File: s.File, Kind: s.Kind}
	if p.File == nil {
		p.File = map[string]any{}
	}
	secrets, err := CheckSecrets(file, s.Secrets)
	if err != nil {
		return Program{}, err
	}
	p.Secrets = secrets
	if p.Permissions, err = permissions.Check(file, s.Permissions); err != nil {
		return Program{}, err
	}
	if p.Apps, err = checkApps(file, s.Needs, s.Holds); err != nil {
		return Program{}, err
	}
	if p.StopGrace, err = stopGrace(file, s.StopGrace); err != nil {
		return Program{}, err
	}
	for _, def := range p.Settings() {
		if def.Default == nil {
			continue
		}
		if _, err := def.Normalize(def.Default); err != nil {
			return Program{}, fmt.Errorf("%s: %w", file, err)
		}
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

func checkApps(file string, needs, holds []string) ([]App, error) {
	var out []App
	for _, n := range needs {
		if err := checkApp(file, "needs", n, out); err != nil {
			return nil, err
		}
		out = append(out, App{Name: n})
	}
	for _, n := range holds {
		if err := checkApp(file, "holds", n, out); err != nil {
			return nil, err
		}
		out = append(out, App{Name: n, Off: true})
	}
	return out, nil
}

func checkApp(file, key, name string, before []App) error {
	switch i := slices.IndexFunc(before, func(o App) bool { return o.Name == name }); {
	case !nameRE.MatchString(name):
		return fmt.Errorf("%s: %s %q: an app's name is lowercase letters, digits and dashes", file, key, name)
	case i >= 0 && before[i].Off == (key == "holds"):
		return fmt.Errorf("%s: %s %s twice", file, key, name)
	case i >= 0:
		return fmt.Errorf("%s: both needs and holds %s: an app it holds closed can't be running for it", file, name)
	}
	return nil
}

func CheckSecrets(file string, in []Secret) ([]Secret, error) {
	var out []Secret
	seen := map[string]bool{}
	for _, s := range in {
		if !nameRE.MatchString(s.Name) {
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

func In(store string) Folder[Program] {
	return Folder[Program]{Dir: store, Noun: "program", Create: "create", Read: load,
		File: func(dir string) string { return filepath.Join(dir, DescriptionFile) },
		Check: func(name, from string, raw []byte) (string, []string, error) {
			p, err := Parse(name, string(raw))
			return DescriptionFile, []string{ExecutableBeside(from, p.Source)}, err
		}}
}

func load(dir string) (Program, error) {
	name := filepath.Base(dir)
	raw, err := os.ReadFile(filepath.Join(dir, DescriptionFile))
	if err != nil {
		return Program{}, err
	}
	p, err := Parse(name, string(raw))
	if err != nil {
		return Program{}, err
	}
	return Locate(p, dir, DescriptionFile)
}

func Locate(p Program, dir, file string) (Program, error) {
	p.Dir, p.Path = dir, filepath.Join(dir, file)
	p.Executable = filepath.Join(dir, filepath.Base(executableOf(p.Source)))
	if info, err := os.Stat(p.Executable); err != nil || !info.Mode().IsRegular() {
		return Program{}, fmt.Errorf("its executable %s is missing: add it again", p.Executable)
	}
	return p, nil
}

func Dir(dataDir string) string { return filepath.Join(dataDir, "programs") }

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
