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

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"github.com/BorysSerbyn/autonomator/core/internal/names"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const ManifestFile = "template.yaml"

const OutputPlaceholder = "{{output}}"

var BuildTimeout = 10 * time.Minute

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

type Form interface {
	Noun() string
	Required() bool
	DescriptionFiles() []string
	Read(t *Template, path, text string) error
}

func isTemplateFolder(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ManifestFile))
	return err == nil
}

func loadFolder(root, dir string, forms []Form) (Template, error) {
	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return Template{}, err
	}
	var m manifest
	if err := yamlfile.DecodeStrict(raw, &m); err != nil {
		return Template{}, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	name := filepath.Base(dir)
	if !names.Valid(name) {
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
		if !slices.Contains(prompts.Platforms, p) {
			return Template{}, fmt.Errorf("%s: platforms: %q isn't one of %s", ManifestFile, p, strings.Join(prompts.Platforms, ", "))
		}
	}
	params := make([]prompts.Param, len(m.Params))
	for i, p := range m.Params {
		params[i] = prompts.Param{Name: p.Name, Type: p.Type, Default: p.Default, Description: p.Description, Enum: p.Enum}
	}
	if t.Params, err = prompts.CheckParams(params); err != nil {
		return Template{}, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Template{}, err
	}
	for _, e := range entries {
		i := slices.IndexFunc(forms, func(f Form) bool { return slices.Contains(f.DescriptionFiles(), e.Name()) })
		if e.IsDir() || i < 0 {
			continue
		}
		if t.DescFile != "" {
			return Template{}, fmt.Errorf("it has both %s and %s: a template is one "+vocabulary.ClockNoun+", "+vocabulary.EventNoun+", stream or app", t.DescFile, e.Name())
		}
		t.DescFile, t.Form, t.Kind = e.Name(), forms[i], forms[i].Noun()
	}
	if t.DescFile == "" {
		return Template{}, fmt.Errorf("it has no description file (%s) beside its %s", strings.Join(descriptionFiles(forms), ", "), ManifestFile)
	}
	src, err := os.ReadFile(filepath.Join(dir, t.DescFile))
	if err != nil {
		return Template{}, err
	}
	t.Source = string(src)
	desc := filepath.Join(t.Dir, t.DescFile)
	if err := t.Form.Read(&t, desc, t.Fill(samples(t.Params))); err != nil {
		return Template{}, fmt.Errorf("%s: %w", t.DescFile, err)
	}
	for i, exe := range t.Executables {
		if rel, err := filepath.Rel(t.Dir, exe); err == nil {
			t.Executables[i] = rel
		}
	}
	if t.Hash, err = t.folderHash(); err != nil {
		return Template{}, err
	}
	return t, nil
}

func descriptionFiles(forms []Form) []string {
	var out []string
	for _, f := range forms {
		out = append(out, f.DescriptionFiles()...)
	}
	return out
}

func (t *Template) Describe(d string) {
	if t.Description == "" {
		t.Description = d
	}
}

func samples(params []prompts.Param) map[string]string {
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

func (t Template) Stage(ctx context.Context, values map[string]string, tmp string, log io.Writer) (string, error) {
	stage := filepath.Join(tmp, "stage")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		return "", err
	}
	desc := filepath.Join(stage, t.DescFile)
	if err := os.WriteFile(desc, []byte(t.Fill(values)), 0o600); err != nil {
		return "", err
	}
	for _, rel := range t.Executables {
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

func checkFolder(t Template, all []Template, forms []Form) error {
	var errs []error
	if !t.Model {
		for _, m := range placeholderRE.FindAllStringSubmatch(t.Source, -1) {
			if !slices.ContainsFunc(t.Params, func(p prompts.Param) bool { return p.Name == m[1] }) {
				errs = append(errs, fmt.Errorf("%s uses {{%s}}, which isn't one of its params", t.DescFile, m[1]))
			}
		}
	}
	exes := t.Executables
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
		errs = append(errs, errors.New("a prompt has no executable to build"))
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
	if _, err := t.Brought(all, forms, nil); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func AppNames(p programs.Program) []string {
	var out []string
	for _, d := range p.Dependencies {
		if d.App != "" {
			out = append(out, d.App)
		}
	}
	return out
}

func (t Template) Brought(all []Template, forms []Form, have func(kind, name string) bool) ([]Template, error) {
	var out []Template
	var errs []error
	for _, b := range t.brings {
		if have != nil && have(b.kind, b.name) {
			continue
		}
		var found []Template
		for _, w := range all {
			if w.Kind == b.kind && w.Name == b.name {
				found = append(found, w)
			}
		}
		required := slices.ContainsFunc(forms, func(f Form) bool { return f.Noun() == b.kind && f.Required() })
		switch {
		case len(found) == 0 && required:
			errs = append(errs, fmt.Errorf("it needs the %s %s, and no template is that %s", b.kind, b.name, b.kind))
		case len(found) > 1:
			errs = append(errs, fmt.Errorf("it needs the %s %s, and %d templates are that %s", b.kind, b.name, len(found), b.kind))
		case len(found) == 1:
			w := found[0]
			if t.On != "" && len(w.Events) > 0 && !slices.Contains(w.Events, t.On) {
				errs = append(errs, fmt.Errorf("it listens for %s, which the %s %s (%s) doesn't declare (%s)", t.On, b.kind, w.Name, w.ID, strings.Join(w.Events, ", ")))
				continue
			}
			out = append(out, w)
		}
	}
	return out, errors.Join(errs...)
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
