// Package programs keeps programs on the user's device: routines that run an
// executable instead of a model. Each is a folder of its own in the programs
// folder, the app's copy of what I added:
//
//	<name>/program.yaml   its description file, as I wrote it
//	<name>/<executable>   the executable it names, copied
//
// The app runs that copy, never the file it was added from, so a file
// changed or swapped where I built it can't run in its place.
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
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

// DescriptionFile is a program's description file's name, in its folder.
const DescriptionFile = "program.yaml"

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// envRE: an environment variable's name.
var envRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Program is one program, as the app keeps it.
type Program struct {
	Name string
	// Dir is its folder in the programs folder; Path its description file there.
	Dir, Path string
	// Executable is the copy that runs, in Dir.
	Executable  string
	Description string
	// Args are passed to it on every run (before --dry-run, on a dry run).
	Args []string
	// Writes is whether it can change anything: a dry run passes it
	// --dry-run, and a run cut off by sleep isn't run again.
	Writes bool
	// Secrets are the secrets it's given, as environment variables.
	Secrets []Secret
	// Permissions are what the OS must allow it (permissions.All), sorted.
	Permissions []string
	// File holds the per-routine settings its file sets (schedule,
	// staleness, timeout), as written. Effective values come from settings.
	File map[string]any
	// Source is the description file as written.
	Source string
	// Kind is what runs it: a program (a routine), a hook or a watcher. It
	// names its secrets, its settings' prefix and what declares its
	// permissions.
	Kind string
}

// Kinds of program: what runs it.
const (
	KindProgram = "program"
	KindHook    = "hook"
	KindWatcher = "watcher"
)

// Key is the setting key of one of its fields: routines.<name>.<field>, a
// hook's hooks.<name>.<field>, a watcher's watchers.<name>.<field>.
func (p Program) Key(field string) string {
	prefix := "routines."
	if p.Kind != KindProgram {
		prefix = p.Kind + "s."
	}
	return prefix + p.Name + "." + field
}

// Secret is a secret a program declares: kept in the secret store under its
// program's name, passed to it as the environment variable Env.
type Secret struct {
	Name string `yaml:"name" json:"name"`
	// Env is the environment variable it's passed as (default: its name in
	// capitals, dashes as underscores).
	Env string `yaml:"env,omitempty" json:"env"`
	// Prompt is what signing in asks for (default: its name).
	Prompt string `yaml:"prompt,omitempty" json:"prompt,omitempty"`
}

// file is the description file as written.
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
}

// Field is one of the description file's fields.
type Field struct {
	Name, Type, Description string
}

// Fields are the description file's fields, for the guide and the docs.
var Fields = []Field{
	{"executable", "path", "Required. The executable, relative to this file's folder (or absolute). It's copied when the program is added."},
	{"writes", "bool", "Required. Whether it can change anything. A dry run passes --dry-run to one that writes, and runs one that doesn't as it is."},
	{"description", "string", "What it does, in a line."},
	{"name", "string", "Its name; when given, it must be the name it's added as."},
	{"args", "list", "Arguments passed on every run."},
	{"schedule", "cron", "When it runs (local time); left out, only by hand."},
	{"staleness", "duration", "How late a missed run may still run (needs schedule)."},
	{"timeout", "duration", "How long a run may take before it's stopped."},
	EachRunField, CatchUpWindowField,
	{"secrets", "list", "Secrets it's given as environment variables: name, and optionally env and prompt."},
	PermissionsField,
}

// EachRunField and CatchUpWindowField are the each-run keys, the same in a
// program's and a program hook's file.
var (
	EachRunField = Field{"each-run", "enum", "supersedes-previous (the default: a run that works makes earlier failures irrelevant) " +
		"or stands-alone (each run's result is its own: one that didn't succeed is a gap until caught up or dismissed)."}
	CatchUpWindowField = Field{"catch-up-window", "duration", "How far back an occurrence without a successful run is a gap (stands-alone; default 14d)."}
)

// PermissionsField is the permissions key, the same in a program's, a
// program hook's and a watcher's file.
var PermissionsField = Field{"permissions", "list", "What the OS must allow it before it can work (" + strings.Join(permissions.Names(), ", ") + "). " +
	"Trusting it covers them; while one isn't granted it doesn't run, and says so."}

// Settings are its settings (Key's), with defaults from its file.
func (p Program) Settings() []settings.Setting {
	switch p.Kind {
	case KindHook:
		return settings.HookSettings(p.Name, p.File, false)
	case KindWatcher:
		return settings.WatcherSettings(p.Name)
	}
	return settings.RoutineSettingsOf(p.Name, p.File, settings.ProgramFields)
}

// Scheduled reports whether its file gives it a schedule.
func (p Program) Scheduled() bool { _, ok := p.File["schedule"]; return ok }

// ValidName reports whether name can name a program (its folder's name).
func ValidName(name string) bool { return nameRE.MatchString(name) }

// Parse validates a description file's text as program name's, without
// anything on disk: the executable it names isn't looked at.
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
		Secrets: f.Secrets, Permissions: f.Permissions, File: settingsOf, Source: source, Kind: KindProgram,
	})
}

// CheckName refuses a name that can't name what (a program, a hook, a
// watcher), and an empty description file.
func CheckName(what, name, source string) error {
	if !nameRE.MatchString(name) {
		return fmt.Errorf("%q can't name %s: lowercase letters, digits and dashes", name, what)
	}
	if strings.TrimSpace(source) == "" {
		return errors.New("the description file is empty")
	}
	return nil
}

// Spec is what a description file says about the executable it runs: a
// program's, a hook's or a watcher's (each file has more keys of its own).
type Spec struct {
	Description string
	Executable  string
	Args        []string
	// Writes is required in a program's and a hook's file; a watcher never
	// writes (nil there means false).
	Writes  *bool
	Secrets []Secret
	// Permissions are what the OS must allow it (permissions.All).
	Permissions []string
	// File are the settings the file sets, as written.
	File   map[string]any
	Source string
	// Kind is what runs it (Program.Kind).
	Kind string
}

// Build validates a spec as name's, from the description file named file
// (for messages), without anything on disk.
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
	// Validate the settings it sets with the same rules `settings set` uses.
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

// CheckSecrets validates secrets as a description file (file) declares
// them, filling in each one's env.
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

// executableOf is the executable a description file names.
func executableOf(source string) string {
	var f struct {
		Executable string `yaml:"executable"`
	}
	_ = yaml.Unmarshal([]byte(source), &f)
	return f.Executable
}

// In is the programs folder store.
func In(store string) Folder[Program] {
	return Folder[Program]{Dir: store, Noun: "program", Create: "create", Read: load,
		File: func(dir string) string { return filepath.Join(dir, DescriptionFile) },
		Check: func(name, from string, raw []byte) (string, string, error) {
			p, err := Parse(name, string(raw))
			return DescriptionFile, ExecutableBeside(from, p.Source), err
		}}
}

// load reads the program in its folder dir.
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

// Locate is p as kept in its folder dir, with its description file named
// file there: its copy of the executable must be there.
func Locate(p Program, dir, file string) (Program, error) {
	p.Dir, p.Path = dir, filepath.Join(dir, file)
	p.Executable = filepath.Join(dir, filepath.Base(executableOf(p.Source)))
	if info, err := os.Stat(p.Executable); err != nil || !info.Mode().IsRegular() {
		return Program{}, fmt.Errorf("its executable %s is missing: add it again", p.Executable)
	}
	return p, nil
}

// Dir is the programs folder inside the app's data folder.
func Dir(dataDir string) string { return filepath.Join(dataDir, "programs") }

// ExecutableBeside is the executable a description file at descPath names:
// relative to its folder, or absolute.
func ExecutableBeside(descPath, source string) string {
	exe := executableOf(source)
	if !filepath.IsAbs(exe) {
		exe = filepath.Join(filepath.Dir(descPath), exe)
	}
	return exe
}

// Checksum is a file's SHA-256, in hex.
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

// ChecksumText is a text's SHA-256, in hex.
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
