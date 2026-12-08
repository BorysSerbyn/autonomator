// Package templates reads the templates shipped with the app: routine files
// and folders tracked in the repo so anyone can install them as is or adapt
// them (project-specific ones included), grouped in tag folders, general to
// specific (e.g. projects/acme/standup.prompt). A routine template is a
// .prompt file: installing one copies it into the routines folder, and its
// parameters' values become per-routine settings. A program, a hook or a
// watcher is a folder (see ManifestFile): installing one stages it, its
// parameters' values filled into its description file, and adds it. The
// app may ship none: an empty or missing folder lists none.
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

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
)

// Template is one template: a routine file, or a folder.
type Template struct {
	// ID is its tag path and name, e.g. "projects/acme/standup".
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is what installing it adds: a routine (an LLM routine), a
	// program, a hook or a watcher.
	Kind string   `json:"kind" jsonschema:"enum=routine,enum=program,enum=hook,enum=watcher"`
	Tags []string `json:"tags"`
	// Project is the project it's for (its folder under projects/, e.g.
	// "acme"); empty for every project or none.
	Project     string   `json:"project,omitempty"`
	Description string   `json:"description,omitempty"`
	Platforms   []string `json:"platforms,omitempty"`
	// Backends it works with (llm.backend values); none: any.
	Backends []string         `json:"backends,omitempty"`
	Params   []routines.Param `json:"params,omitempty"`
	// Build is how its executable is built when it's installed (a program's,
	// a hook's or a watcher's that ships as source).
	Build *Build `json:"build,omitempty"`
	// Watcher is a hook's: the watcher it listens to, installed with it (from
	// its template) when it isn't there.
	Watcher string `json:"watcher,omitempty"`
	// Version is its version (autonomator.version, or template.yaml's
	// version), for me to read, and Changes what changed in it. Hash is its
	// content's (Hash): what tells whether it changed since it was installed.
	Version string           `json:"version,omitempty"`
	Changes string           `json:"changes,omitempty"`
	Hash    string           `json:"hash"`
	Path    string           `json:"-"`
	Routine routines.Routine `json:"-"`
	// A folder template's folder, the templates folder it's in, its
	// description file's name and text (parameters unfilled), a hook's event
	// type and a watcher's.
	Dir, Root, DescFile, Source string   `json:"-"`
	On                          string   `json:"-"`
	Events                      []string `json:"-"`
}

// ProjectsTag is the folder whose subfolders are projects.
const ProjectsTag = "projects"

// projectOf is the project a template's tags put it in.
func projectOf(tags []string) string {
	if len(tags) >= 2 && tags[0] == ProjectsTag {
		return tags[1]
	}
	return ""
}

// Projects are the projects templates are made for, sorted.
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

// RunsHere reports whether the template supports this OS.
func (t Template) RunsHere() bool {
	return len(t.Platforms) == 0 || slices.Contains(t.Platforms, routines.Platform())
}

// NeedsModel reports whether what it adds runs on a model: an LLM routine or a prompt hook.
func (t Template) NeedsModel() bool {
	return t.Kind == KindRoutine || t.DescFile == hooks.PromptFile
}

// Supports reports whether the template works with backend (an llm.backend
// value): only what runs on a model depends on one.
func (t Template) Supports(backend string) bool {
	return !t.NeedsModel() || t.Routine.Supports(backend)
}

// List returns every template under dir, by ID; none when dir is empty or
// missing. Each tag folder is read as a routines folder, so templates follow
// exactly the rules routines do; a template that doesn't load is an error
// (templates ship with the app and are tested, so that's a packaging bug).
func List(dir string) ([]Template, error) {
	folders, tfolders, err := scan(dir)
	if err != nil {
		return nil, err
	}
	var out []Template
	for _, folder := range tfolders {
		t, err := loadFolder(dir, folder)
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
				ID: strings.Join(append(slices.Clone(tags), r.Name), "/"), Name: r.Name, Kind: KindRoutine, Tags: tags, Project: projectOf(tags),
				Description: r.Description, Platforms: r.Platforms, Backends: r.Backends, Params: r.Params, Path: r.Path, Routine: r,
				Version: r.Version, Changes: r.Changes, Hash: TextHash(r.Source),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// scan finds the folders under dir holding routine templates and the
// template folders (holding ManifestFile, whose files aren't routine
// templates), each sorted; none when dir is missing.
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

// Check is what every template shipped must pass. A routine's, beyond
// loading as a routine: it includes the memories partial, and it renders
// through Genkit with the inputs every run gets, anchored in the run's time
// (today or since) and with no template syntax left. A folder's: its
// ManifestFile and description file load (parameters filled with samples),
// its placeholders are its parameters, its executable is there or its build
// is well-formed (a command writing to OutputPlaceholder, in a folder within
// the templates folder), and a hook's watcher is one template's, declaring
// its event type. Builds aren't run. The builds' tests run it on their
// templates folder.
func Check(dir string) error {
	folders, tfolders, err := scan(dir)
	if err != nil {
		return err
	}
	var errs []error
	var loaded []Template
	for _, folder := range tfolders {
		t, err := loadFolder(dir, folder)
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
	now := time.Date(2026, 11, 17, 9, 15, 0, 0, time.Local) // a Tuesday: since is Monday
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
	req, err := p.Render(context.Background(), routines.Inputs(occurrence.New(occurrence.Schedule, now)))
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

// Find returns the template with the given ID.
func Find(dir, id string) (Template, error) {
	all, err := List(dir)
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

// Copy writes the template's file into the routines folder as <name>.prompt,
// refusing to overwrite an existing routine.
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
