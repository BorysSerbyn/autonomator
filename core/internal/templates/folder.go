package templates

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const ManifestFile = "template.yaml"

const OutputPlaceholder = "{{output}}"

var BuildTimeout = 10 * time.Minute

const (
	KindRoutine = "routine"
	KindProgram = "program"
	KindHook    = "hook"
	KindStream  = "stream"
	KindApp     = "app"
)

type Build struct {
	Command []string `yaml:"command" json:"command" desc:"Command is run with its first word looked up on my PATH; one argument\nholds OutputPlaceholder, where the executable must be written."`
	Dir     string   `yaml:"dir,omitempty" json:"dir,omitempty" desc:"Dir is the folder it runs in, relative to the template's (its source,\nwithin the templates folder, e.g. one several templates share): it's\ncopied to a temporary folder first. Default: the template's own."`
}

type manifest struct {
	Version     string       `yaml:"version"`
	Changes     string       `yaml:"changes"`
	Description string       `yaml:"description"`
	Platforms   []string     `yaml:"platforms"`
	Params      []paramInput `yaml:"params"`
	Build       *Build       `yaml:"build"`
}

type paramInput struct {
	Name        string   `yaml:"name"`
	Type        string   `yaml:"type"`
	Default     any      `yaml:"default"`
	Description string   `yaml:"description"`
	Enum        []string `yaml:"enum"`
}

var descriptionFiles = map[string]string{
	programs.DescriptionFile:      KindProgram,
	hooks.DescriptionFile:         KindHook,
	hooks.PromptFile:              KindHook,
	streams.DescriptionFile:       KindStream,
	streams.FormerDescriptionFile: KindStream,
	apps.DescriptionFile:          KindApp,
}

func isTemplateFolder(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ManifestFile))
	return err == nil
}

func loadFolder(root, dir string) (Template, error) {
	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return Template{}, err
	}
	var m manifest
	if err := yamlfile.DecodeStrict(raw, &m); err != nil {
		return Template{}, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	name := filepath.Base(dir)
	if !programs.ValidName(name) {
		return Template{}, fmt.Errorf("%q can't name a template: lowercase letters, digits and dashes", name)
	}
	rel, _ := filepath.Rel(root, dir)
	parts := strings.Split(filepath.ToSlash(rel), "/")
	tags := parts[:len(parts)-1]
	t := Template{
		ID: strings.Join(parts, "/"), Name: name, Tags: tags, Project: projectOf(tags),
		Description: m.Description, Platforms: m.Platforms, Build: m.Build, Dir: dir, Root: root,
		Version: strings.TrimSpace(m.Version), Changes: strings.TrimSpace(m.Changes),
	}
	for _, p := range m.Platforms {
		if !slices.Contains(routines.Platforms, p) {
			return Template{}, fmt.Errorf("%s: platforms: %q isn't one of %s", ManifestFile, p, strings.Join(routines.Platforms, ", "))
		}
	}
	params := make([]routines.Param, len(m.Params))
	for i, p := range m.Params {
		params[i] = routines.Param{Name: p.Name, Type: p.Type, Default: p.Default, Description: p.Description, Enum: p.Enum}
	}
	if t.Params, err = routines.CheckParams(params); err != nil {
		return Template{}, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	for file, kind := range descriptionFiles {
		if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
			continue
		}
		if t.DescFile != "" {
			return Template{}, fmt.Errorf("it has both %s and %s: a template is one program, hook, stream or app", t.DescFile, file)
		}
		t.DescFile, t.Kind = file, kind
	}
	if t.DescFile == "" {
		return Template{}, fmt.Errorf("it has no %s, %s, %s, %s or %s beside its %s", programs.DescriptionFile, hooks.DescriptionFile,
			hooks.PromptFile, streams.DescriptionFile, apps.DescriptionFile, ManifestFile)
	}
	src, err := os.ReadFile(filepath.Join(dir, t.DescFile))
	if err != nil {
		return Template{}, err
	}
	t.Source = string(src)
	if err := t.parse(t.Fill(samples(t.Params))); err != nil {
		return Template{}, fmt.Errorf("%s: %w", t.DescFile, err)
	}
	if t.Hash, err = t.folderHash(); err != nil {
		return Template{}, err
	}
	return t, nil
}

func (t *Template) parse(text string) error {
	path := filepath.Join(t.Dir, t.DescFile)
	switch t.Kind {
	case KindProgram:
		p, err := programs.Parse(t.Name, text)
		if err != nil {
			return err
		}
		t.describe(p.Description)
		t.Needs = appNames(p)
	case KindHook:
		h, err := hooks.Parse(t.Name, path, text)
		if err != nil {
			return err
		}
		if err := hooks.RequireOutcome(h); err != nil {
			return err
		}
		t.describe(h.Description)
		t.Stream, t.On = h.On.Stream, h.On.Type
		if h.Program != nil {
			t.Needs = appNames(*h.Program)
		}
	case KindStream:
		w, err := streams.Parse(t.Name, text)
		if err != nil {
			return err
		}
		t.describe(w.Description)
		for _, e := range w.Events {
			t.Events = append(t.Events, e.Type)
		}
		t.Needs = appNames(w.Program)
	case KindApp:
		d, err := apps.Parse(t.Name, text)
		if err != nil {
			return err
		}
		t.describe(d.Description)
	}
	return nil
}

func (t *Template) describe(d string) {
	if t.Description == "" {
		t.Description = d
	}
}

func samples(params []routines.Param) map[string]string {
	out := map[string]string{}
	for _, p := range params {
		v := p.DefaultText
		if p.Required {
			switch {
			case len(p.Enum) > 0:
				v = p.Enum[0]
			case p.Type == "int", p.Type == "number", p.Type == "percent":
				v = "1"
			case p.Type == "cron":
				v = "0 9 * * *"
			case p.Type == "bool":
				v = "true"
			case p.Type == "duration":
				v = "1h"
			default:
				v = "sample"
			}
		}
		out[p.Name] = v
	}
	return out
}

func (t Template) Fill(values map[string]string) string {
	text := t.Source
	for _, p := range t.Params {
		v, ok := values[p.Name]
		if !ok {
			v = p.DefaultText
		}
		text = strings.ReplaceAll(text, "{{"+p.Name+"}}", v)
	}
	return text
}

func (t Template) Executables() []string {
	desc := filepath.Join(t.Dir, t.DescFile)
	var exes []string
	switch {
	case t.Kind == KindRoutine || t.DescFile == hooks.PromptFile:
	case t.Kind == KindApp:
		d, _ := apps.Parse(t.Name, t.Source)
		exes = []string{programs.Beside(desc, d.Running), programs.Beside(desc, d.Start), programs.Beside(desc, d.Stop)}
	default:
		exes = []string{programs.ExecutableBeside(desc, t.Source)}
	}
	for i, exe := range exes {
		if rel, err := filepath.Rel(t.Dir, exe); err == nil {
			exes[i] = rel
		}
	}
	return exes
}

func (t Template) Stage(ctx context.Context, values map[string]string, tmp string, log io.Writer) (string, error) {
	stage := filepath.Join(tmp, "stage")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		return "", err
	}
	desc := filepath.Join(stage, t.DescFile)
	if err := os.WriteFile(desc, []byte(t.Fill(values)), 0o600); err != nil {
		return "", err
	}
	for _, rel := range t.Executables() {
		exe := filepath.Join(stage, rel)
		if err := os.MkdirAll(filepath.Dir(exe), 0o700); err != nil {
			return "", err
		}
		if t.Build != nil {
			return desc, t.build(ctx, filepath.Join(tmp, "src"), exe, log)
		}
		if err := copyFile(filepath.Join(t.Dir, rel), exe); err != nil {
			return "", err
		}
	}
	return desc, nil
}

func (t Template) build(ctx context.Context, src, out string, log io.Writer) error {
	b := t.Build
	if _, err := exec.LookPath(b.Command[0]); err != nil {
		return fmt.Errorf("installing %s builds it with %s, which isn't installed (not found on PATH): install it, then try again",
			t.ID, b.Command[0])
	}
	if err := copyTree(filepath.Join(t.Dir, b.Dir), src); err != nil {
		return err
	}
	args := make([]string, len(b.Command)-1)
	for i, a := range b.Command[1:] {
		args[i] = strings.ReplaceAll(a, OutputPlaceholder, out)
	}
	ctx, cancel := context.WithTimeout(ctx, BuildTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, b.Command[0], args...)
	cmd.Dir = src
	var said tail
	cmd.Stdout, cmd.Stderr = io.MultiWriter(log, &said), io.MultiWriter(log, &said)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("building %s (%s) failed: %w\n%s", t.ID, strings.Join(b.Command, " "), err, said.String())
	}
	if info, err := os.Stat(out); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("building %s (%s) wrote no executable at %s", t.ID, strings.Join(b.Command, " "), OutputPlaceholder)
	}
	return nil
}

type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 2048 {
		t.b = t.b[len(t.b)-2048:]
	}
	return len(p), nil
}

func (t *tail) String() string { return strings.TrimSpace(string(t.b)) }

var placeholderRE = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)

func checkFolder(t Template, all []Template) error {
	var errs []error
	if t.DescFile != hooks.PromptFile {
		for _, m := range placeholderRE.FindAllStringSubmatch(t.Source, -1) {
			if !slices.ContainsFunc(t.Params, func(p routines.Param) bool { return p.Name == m[1] }) {
				errs = append(errs, fmt.Errorf("%s uses {{%s}}, which isn't one of its params", t.DescFile, m[1]))
			}
		}
	}
	exes := t.Executables()
	for _, rel := range exes {
		if filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			errs = append(errs, fmt.Errorf("its executable %s isn't in the template's folder", rel))
		}
		if t.Build == nil {
			info, err := os.Stat(filepath.Join(t.Dir, rel))
			if err != nil || !programs.IsExecutable(filepath.Join(t.Dir, rel), info) {
				errs = append(errs, fmt.Errorf("its executable %s isn't there, or can't be run (or declare a build)", rel))
			}
		}
	}
	switch {
	case t.Build != nil && len(exes) == 0:
		errs = append(errs, errors.New("an LLM hook has no executable to build"))
	case t.Build != nil && len(exes) > 1:
		errs = append(errs, errors.New("an app's start and stop scripts are copied, not built"))
	}
	if b := t.Build; b != nil {
		switch {
		case len(b.Command) == 0 || strings.TrimSpace(b.Command[0]) == "":
			errs = append(errs, errors.New("build.command is empty"))
		case !slices.ContainsFunc(b.Command[1:], func(a string) bool { return strings.Contains(a, OutputPlaceholder) }):
			errs = append(errs, fmt.Errorf("build.command doesn't say where the executable goes (%s)", OutputPlaceholder))
		}
		dir := filepath.Join(t.Dir, b.Dir)
		if rel, err := filepath.Rel(t.Root, dir); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			errs = append(errs, fmt.Errorf("build.dir %s is outside the templates folder", b.Dir))
		} else if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			errs = append(errs, fmt.Errorf("build.dir %s isn't a folder", b.Dir))
		}
	}
	if t.Kind == KindHook {
		if _, err := StreamOf(all, t); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func appNames(p programs.Program) []string {
	var out []string
	for _, app := range p.Apps {
		out = append(out, app.Name)
	}
	return out
}

func AppsOf(all []Template, t Template) []Template {
	var out []Template
	for _, name := range t.Needs {
		if i := slices.IndexFunc(all, func(x Template) bool { return x.Kind == KindApp && x.Name == name && x.RunsHere() }); i >= 0 {
			out = append(out, all[i])
		}
	}
	return out
}

func StreamOf(all []Template, hook Template) (Template, error) {
	var found []Template
	for _, w := range all {
		if w.Kind == KindStream && w.Name == hook.Stream {
			found = append(found, w)
		}
	}
	switch {
	case len(found) == 0:
		return Template{}, fmt.Errorf("it listens to the stream %s, and no template is that stream", hook.Stream)
	case len(found) > 1:
		return Template{}, fmt.Errorf("it listens to the stream %s, and %d templates are that stream", hook.Stream, len(found))
	}
	w := found[0]
	if hook.On != "" && len(w.Events) > 0 && !slices.Contains(w.Events, hook.On) {
		return Template{}, fmt.Errorf("it listens for %s, which the stream %s (%s) doesn't declare (%s)", hook.On, w.Name, w.ID, strings.Join(w.Events, ", "))
	}
	return w, nil
}

func copyFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, info.Mode().Perm())
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		to := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(to, 0o700)
		case d.Type().IsRegular():
			return copyFile(path, to)
		}
		return nil
	})
}
