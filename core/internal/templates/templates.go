package templates

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/firebase/genkit/go/genkit"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type Template struct {
	ID                          string          `json:"id" desc:"ID is its tag path and name, e.g. \"projects/acme/standup\"."`
	Name                        string          `json:"name"`
	Kind                        string          `json:"kind" jsonschema:"enum=routine,enum=program,enum=hook,enum=stream,enum=app,enum=plugin,enum=dataset" desc:"Kind is what installing it adds, as its enum value names it: a\nprompt on a schedule, a program, a prompt on events, a stream, an app, a\nplugin or a dataset."`
	Tags                        []string        `json:"tags"`
	Project                     string          `json:"project,omitempty" desc:"Project is the project it's for (its folder under projects/, e.g.\n\"acme\"); empty for every project or none."`
	Description                 string          `json:"description,omitempty"`
	Platforms                   []string        `json:"platforms,omitempty"`
	LLMProviders                []string        `json:"llmProviders,omitempty" desc:"LLMProviders are the providers its author lists, in order of preference: once installed, it runs on the first that's set up and enabled, and another list can be set. Absent for a program, a stream or an app, and for a prompt that lists none: it runs once it's given a list."`
	Params                      []prompts.Param `json:"params,omitempty"`
	Build                       *Build          `json:"build,omitempty" desc:"Build is how its executable is built when it's installed (a program's\nor a stream's that ships as source)."`
	With                        []string        `json:"with,omitempty" desc:"With are the templates it brings, by ID: everything it depends on\nthat a template is, itself or through another it brings (the automations\nit relies on, its plugins, the datasets they use, the stream it listens\nto, the apps they need), what the others need first. Those that aren't\ninstalled are installed with it. A plugin or an app that doesn't run on\nthis OS is left out, with what only it needs."`
	Version                     string          `json:"version,omitempty" desc:"Version is its version (autonomator.version, or template.yaml's\nversion), for me to read, and Changes what changed in it. Hash is its\ncontent's (Hash): what tells whether it changed since it was installed."`
	Changes                     string          `json:"changes,omitempty"`
	Hash                        string          `json:"hash"`
	Path                        string          `json:"-"`
	Prompt                      prompts.Prompt  `json:"-"`
	Dir, Root, DescFile, Source string          `json:"-"`
	Form                        Form            `json:"-"`
	Model                       bool            `json:"-"`
	Executables                 []string        `json:"-"`
	On                          string          `json:"-"`
	Events                      []string        `json:"-"`
	brings                      []brought
}

type brought struct {
	form Form
	name string
}

func (t *Template) Brings(form Form, names ...string) {
	for _, n := range names {
		t.brings = append(t.brings, brought{form, n})
	}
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
	return len(t.Platforms) == 0 || slices.Contains(t.Platforms, prompts.Platform())
}

func (t Template) Folder() bool { return t.Dir != "" }

func providersOf(r prompts.Definition) (names []string) {
	list, _ := r.Values[settings.LLMProvidersField].(settings.LLMProviders)
	for _, p := range list {
		names = append(names, p.Name)
	}
	return names
}

func List(dir string, hook Form, forms ...Form) (list []Template, skipped []error, err error) {
	folders, tfolders, err := scan(dir)
	if err != nil {
		return nil, nil, err
	}
	var out []Template
	for _, folder := range tfolders {
		t, err := loadFolder(dir, folder, forms)
		if err != nil {
			skipped = append(skipped, fmt.Errorf("template %s: %w", folder, err))
			continue
		}
		out = append(out, t)
	}
	for _, folder := range folders {
		set, err := prompts.Load(folder)
		if err != nil {
			return nil, nil, err
		}
		for _, b := range set.Broken {
			skipped = append(skipped, fmt.Errorf("template %w", b))
		}
		rel, _ := filepath.Rel(dir, folder)
		var tags []string
		if rel != "." {
			tags = strings.Split(filepath.ToSlash(rel), "/")
		}
		for _, r := range set.Prompts {
			t := Template{
				ID: strings.Join(append(slices.Clone(tags), r.Name()), "/"), Name: r.Name(), Kind: hook.Noun(), Form: hook, Model: true, Tags: tags, Project: projectOf(tags),
				Description: r.Description(), Platforms: r.Platforms, LLMProviders: providersOf(r), Params: r.Params, Path: r.Path(), Source: r.Source(), Prompt: r.Prompt,
				Version: r.Version, Changes: r.Changes, Hash: TextHash(r.Source()),
			}
			if err := hook.Read(&t, r.Path(), r.Source()); err != nil {
				skipped = append(skipped, fmt.Errorf("template %s: %w", r.Path(), err))
				continue
			}
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	for i := range out {
		with, _ := out[i].Brought(out, nil)
		for _, w := range with {
			out[i].With = append(out[i].With, w.ID)
		}
	}
	return out, skipped, nil
}

func scan(dir string) (promptFolders, templateFolders []string, err error) {
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != dir && isTemplateFolder(path) {
			templateFolders = append(templateFolders, path)
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(path, prompts.Ext) && !slices.Contains(promptFolders, filepath.Dir(path)) {
			promptFolders = append(promptFolders, filepath.Dir(path))
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	sort.Strings(promptFolders)
	sort.Strings(templateFolders)
	return promptFolders, templateFolders, err
}

func Check(dir string, prompt Form, forms []Form) error {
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
		if err := checkFolder(t); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.Dir, err))
		}
	}
	all, _, err := List(dir, prompt, forms...)
	if err != nil {
		return err
	}
	for _, t := range all {
		if _, err := t.broughtAnywhere(all); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.ID, err))
		}
	}
	now := time.Date(2026, 11, 17, 9, 15, 0, 0, time.Local)
	for _, folder := range folders {
		set, err := prompts.Load(folder)
		if err != nil {
			return err
		}
		if err := checked(set, prompt); err != nil {
			errs = append(errs, err)
		}
		for _, r := range set.Prompts {
			if err := checkOne(set, r, now); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", r.Path(), err))
			}
		}
	}
	return errors.Join(errs...)
}

func checkOne(set *prompts.Set, r prompts.Definition, now time.Time) error {
	if err := prompts.RequireOutcome(r.Prompt); err != nil {
		return err
	}
	if !strings.Contains(r.Source(), "{{> memories}}") {
		return errors.New("it lacks {{> memories}}")
	}
	const memories = "MEMORIES-HERE"
	g := genkit.Init(context.Background())
	for name, src := range prompts.WithMemories(set.Partials, memories) {
		genkit.DefinePartial(g, name, src)
	}
	p, err := genkit.LoadPromptFromSource(g, r.Source(), r.Name(), "")
	if err != nil {
		return fmt.Errorf("load: %w", err)
	}
	req, err := p.Render(context.Background(), prompts.Inputs(occurrence.At("", occurrence.OnEvent, now)))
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

func Find(dir, id string, hook Form, forms ...Form) (Template, error) {
	all, _, err := List(dir, hook, forms...)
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

func checked(set *prompts.Set, prompt Form) error {
	var errs []error
	for _, b := range set.Broken {
		errs = append(errs, b)
	}
	for _, p := range set.Prompts {
		if err := prompt.Read(&Template{Name: p.Name()}, p.Path(), p.Source()); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.Path(), err))
		}
	}
	return errors.Join(errs...)
}
