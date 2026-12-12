package templates

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/firebase/genkit/go/genkit"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
)

type Template struct {
	ID                          string           `json:"id" desc:"ID is its tag path and name, e.g. \"projects/acme/standup\"."`
	Name                        string           `json:"name"`
	Kind                        string           `json:"kind" jsonschema:"enum=routine,enum=program,enum=hook,enum=stream,enum=app" desc:"Kind is what installing it adds: a routine (an LLM routine), a\nprogram, a hook, a stream or an app."`
	Tags                        []string         `json:"tags"`
	Project                     string           `json:"project,omitempty" desc:"Project is the project it's for (its folder under projects/, e.g.\n\"acme\"); empty for every project or none."`
	Description                 string           `json:"description,omitempty"`
	Platforms                   []string         `json:"platforms,omitempty"`
	Backends                    []string         `json:"backends,omitempty" desc:"Backends it works with (llm.backend values); none: any."`
	Params                      []routines.Param `json:"params,omitempty"`
	Build                       *Build           `json:"build,omitempty" desc:"Build is how its executable is built when it's installed (a program's,\na hook's or a stream's that ships as source)."`
	Stream                      string           `json:"stream,omitempty" desc:"Stream is a hook's: the stream it listens to, installed with it (from\nits template) when it isn't there."`
	Apps                        []string         `json:"apps,omitempty" desc:"Apps are the apps it needs running or holds closed (a program's, a\nhook's or a stream's): their app templates are installed with it while\nthose apps aren't installed."`
	Version                     string           `json:"version,omitempty" desc:"Version is its version (autonomator.version, or template.yaml's\nversion), for me to read, and Changes what changed in it. Hash is its\ncontent's (Hash): what tells whether it changed since it was installed."`
	Changes                     string           `json:"changes,omitempty"`
	Hash                        string           `json:"hash"`
	Path                        string           `json:"-"`
	Routine                     routines.Routine `json:"-"`
	Dir, Root, DescFile, Source string           `json:"-"`
	Form                        Form             `json:"-"`
	Model                       bool             `json:"-"`
	Executables                 []string         `json:"-"`
	On                          string           `json:"-"`
	Events                      []string         `json:"-"`
}

const ProjectsTag = "projects"

func projectOf(tags []string) string {
	if len(tags) >= 2 && tags[0] == ProjectsTag {
		return tags[1]
	}
	return ""
}

func Projects(list []Template) []string {
	var out []string
	for _, t := range list {
		if t.Project != "" && !slices.Contains(out, t.Project) {
			out = append(out, t.Project)
		}
	}
	slices.Sort(out)
	return out
}

func (t Template) RunsHere() bool {
	return len(t.Platforms) == 0 || slices.Contains(t.Platforms, routines.Platform())
}

func (t Template) Folder() bool { return t.Dir != "" }

func (t Template) Supports(backend string) bool {
	return !t.Model || t.Routine.Supports(backend)
}

func List(dir string, routine Form, forms ...Form) ([]Template, error) {
	folders, tfolders, err := scan(dir)
	if err != nil {
		return nil, err
	}
	var out []Template
	for _, folder := range tfolders {
		t, err := loadFolder(dir, folder, forms)
		if err != nil {
			return nil, fmt.Errorf("template %s: %w", folder, err)
		}
		out = append(out, t)
	}
	for _, folder := range folders {
		set, err := routines.Load(folder)
		if err != nil {
			return nil, err
		}
		if len(set.Errors) > 0 {
			return nil, fmt.Errorf("template %w", set.Errors[0])
		}
		rel, _ := filepath.Rel(dir, folder)
		var tags []string
		if rel != "." {
			tags = strings.Split(filepath.ToSlash(rel), "/")
		}
		for _, r := range set.Routines {
			out = append(out, Template{
				ID: strings.Join(append(slices.Clone(tags), r.Name), "/"), Name: r.Name, Kind: routine.Noun(), Form: routine, Model: true, Tags: tags, Project: projectOf(tags),
				Description: r.Description, Platforms: r.Platforms, Backends: r.Backends, Params: r.Params, Path: r.Path, Routine: r,
				Version: r.Version, Changes: r.Changes, Hash: TextHash(r.Source),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func scan(dir string) (routineFolders, templateFolders []string, err error) {
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != dir && isTemplateFolder(path) {
			templateFolders = append(templateFolders, path)
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(path, routines.Ext) && !slices.Contains(routineFolders, filepath.Dir(path)) {
			routineFolders = append(routineFolders, filepath.Dir(path))
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	sort.Strings(routineFolders)
	sort.Strings(templateFolders)
	return routineFolders, templateFolders, err
}

func Check(dir string, forms []Form) error {
	folders, tfolders, err := scan(dir)
	if err != nil {
		return err
	}
	var errs []error
	var loaded []Template
	for _, folder := range tfolders {
		t, err := loadFolder(dir, folder, forms)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", folder, err))
			continue
		}
		loaded = append(loaded, t)
	}
	for _, t := range loaded {
		if err := checkFolder(t, loaded); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.Dir, err))
		}
	}
	now := time.Date(2026, 11, 17, 9, 15, 0, 0, time.Local)
	for _, folder := range folders {
		set, err := routines.Load(folder)
		if err != nil {
			return err
		}
		for _, e := range set.Errors {
			errs = append(errs, e)
		}
		for _, r := range set.Routines {
			if err := checkOne(set, r, now); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", r.Path, err))
			}
		}
	}
	return errors.Join(errs...)
}

func checkOne(set *routines.Set, r routines.Routine, now time.Time) error {
	if err := routines.RequireOutcome(r); err != nil {
		return err
	}
	if !strings.Contains(r.Source, "{{> memories}}") {
		return errors.New("it lacks {{> memories}}")
	}
	const memories = "MEMORIES-HERE"
	g := genkit.Init(context.Background())
	for name, src := range set.PromptPartials(memories) {
		genkit.DefinePartial(g, name, src)
	}
	p, err := genkit.LoadPromptFromSource(g, r.Source, r.Name, "")
	if err != nil {
		return fmt.Errorf("load: %w", err)
	}
	req, err := p.Render(context.Background(), routines.Inputs(occurrence.At("", occurrence.OnEvent, now)))
	if err != nil {
		return fmt.Errorf("render: %w", err)
	}
	var text strings.Builder
	for _, m := range req.Messages {
		for _, c := range m.Content {
			text.WriteString(c.Text)
		}
	}
	got := text.String()
	switch {
	case !strings.Contains(got, memories):
		return errors.New("the rendered prompt lacks its memories")
	case !strings.Contains(got, "Tuesday 2026-11-17") && !strings.Contains(got, "Monday 2026-11-16"):
		return errors.New("the rendered prompt uses neither today nor since")
	case strings.Contains(got, "{{"):
		return errors.New("unrendered template syntax is left in the rendered prompt")
	}
	return nil
}

func Find(dir, id string, routine Form, forms ...Form) (Template, error) {
	all, err := List(dir, routine, forms...)
	if err != nil {
		return Template{}, err
	}
	for _, t := range all {
		if t.ID == id {
			return t, nil
		}
	}
	if len(all) == 0 {
		return Template{}, fmt.Errorf("no template %q: this app ships no templates", id)
	}
	ids := make([]string, 0, len(all))
	for _, t := range all {
		ids = append(ids, t.ID)
	}
	return Template{}, fmt.Errorf("no template %q (have: %s)", id, strings.Join(ids, ", "))
}

func Copy(t Template, routinesDir, name string) (string, error) {
	src, err := os.ReadFile(t.Path)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(routinesDir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(routinesDir, name+routines.Ext)
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("a routine named %q already exists (%s); install under another name with --as", name, dst)
	}
	if err != nil {
		return "", err
	}
	if _, err := f.Write(src); err != nil {
		_ = f.Close()
		_ = os.Remove(dst)
		return "", err
	}
	return dst, f.Close()
}
