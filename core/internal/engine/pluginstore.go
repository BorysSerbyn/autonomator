package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type pluginDefinition struct {
	plugins.Definition
	Approval trust.Approval
}

func (x *pluginDefinition) Store() Store                   { return Plugins }
func (x *pluginDefinition) Section() string                { return Plugins.Name() }
func (x *pluginDefinition) secrets() []programs.Secret     { return nil }
func (x *pluginDefinition) executables() map[string]string { return x.Files }
func (x *pluginDefinition) turnOn(*App) (TurnOn, error)    { return TurnOn{}, nil }

func (x *pluginDefinition) approved() (trust.Approval, error) {
	if !x.Stopped.IsZero() {
		return x.Approval, &said.Error{Text: x.Stopped}
	}
	return x.Approval, nil
}

func (x *pluginDefinition) coming(*App) coming {
	p := newPlugin(x.Name())
	return coming{Installation: x, needs: whatAPluginNeeds(x.Plugin()), says: func(_ context.Context, is *statustree.Status, _ []dependsOn) DependencyFacts {
		return p.described(is, fileSays[pluginDefinition]{def: x, unusable: notTrustedYet}, nil)
	}}
}

func approvedPlugin(d plugins.Definition, err error) (Installation, error) {
	if err != nil {
		return nil, err
	}
	p := &trust.Plugin{Description: programs.ChecksumText(d.Source()), Secrets: plugins.StoredKeys(d.Spec)}
	if d.PluginSource != "" {
		p.ItsPlugin = programs.ChecksumText(d.PluginSource)
	}
	for path, sum := range d.Files {
		if p.Files == nil {
			p.Files = map[string]string{}
		}
		name, _ := filepath.Rel(d.Folder, path)
		p.Files[filepath.ToSlash(name)] = sum
	}
	return &pluginDefinition{d, trust.Approval{Plugin: p}}, nil
}

func (x *pluginDefinition) placed(l Layout, staged string) (Installation, error) {
	return approvedPlugin(plugins.Placed(Plugins.folder(l), x.Definition, staged))
}

func (x *pluginDefinition) define(ctx context.Context, a *App, how howDefined, log io.Writer) (done Defined, err error) {
	name, dir, staged := x.Name(), Plugins.folder(a.Layout), how.Staged
	_ = a.graph.settle(ctx)
	replaces := a.graph.at(Plugins, name) != nil
	if replaces && !how.Replace {
		return done, said.Errorf("%s: use --replace to replace it", a.graph.nameTaken(Plugins, name))
	}
	if err := installation.Nameable("a plugin", name); err != nil && !replaces {
		return done, err
	}
	if staged == "" {
		if staged, err = plugins.Stage(dir, name); err != nil {
			return done, err
		}
		defer func() { _ = os.RemoveAll(staged) }()
	}
	if !how.Unapproved {
		trial, err := a.trial(ctx, x.Definition, staged, log)
		if err != nil {
			return done, err
		}
		done.Trial = &trial
	}
	placed, err := a.written(ctx, x, staged, replaces)
	if err != nil {
		return Defined{}, err
	}
	done.Path = placed.Path()
	if how.Unapproved {
		return done, nil
	}
	ap, err := placed.approved()
	if err != nil {
		return Defined{}, err
	}
	return done, a.trustWith(map[string]trust.Approval{Plugins.key(name): ap})
}

func (x *pluginDefinition) tried(ctx context.Context, a *App, staged string, log io.Writer) error {
	_, err := a.trial(ctx, x.Definition, staged, log)
	return err
}

func (a *App) trial(ctx context.Context, d plugins.Definition, staged string, log io.Writer) (t plugins.Trial, err error) {
	d, err = plugins.Staged(d, staged)
	if err != nil {
		return t, err
	}
	p, of := d.Plugin(), a.graph.pluginNamed(d.AccountOf)
	switch {
	case !p.Stopped.IsZero():
		return t, &said.Error{Text: p.Stopped}
	case p.AccountOf == "":
		fmt.Fprintf(log, "Trying %s: starting it, MCP handshake, listing its tools…\n", p.Name)
		if t, err = a.Plugins.Try(ctx, p, p.HasItsOwnCode()); err != nil {
			return t, fmt.Errorf("trial failed, nothing added: %w", err)
		}
		return t, nil
	case !of.stopped().IsZero():
		return t, &said.Error{Text: of.stopped()}
	case !plugins.SignsIn(p.Spec):
		return t, fmt.Errorf("%s has no credentials of its own: an account of it would be the same server again", p.AccountOf)
	}
	return plugins.Trial{NeedsSignIn: true}, nil
}

func (x *pluginDefinition) stage(l Layout) (string, error) {
	return plugins.StageFolder(Plugins.folder(l), x.Name(), filepath.Dir(x.Path()))
}

func (x *pluginDefinition) write(l Layout, staged string) error {
	return plugins.Write(Plugins.folder(l), x.Definition, staged)
}

type pluginStore struct{ place }

func (s *pluginStore) node(name string) definedByFile { return newPlugin(name) }

func (s *pluginStore) read(l Layout, name string) (Definition, error) {
	return approvedPlugin(plugins.ReadIn(s.dir(l), name))
}

func (s *pluginStore) onDisk(l Layout) func(name string) (string, error) {
	return func(name string) (string, error) { return plugins.OnDisk(s.dir(l), name) }
}

func (s *pluginStore) watched(l Layout) (files []string) {
	names, _ := s.names(l)
	for _, name := range names {
		files = append(files, plugins.FilesIn(filepath.Join(s.dir(l), name))...)
	}
	return files
}

func (s *pluginStore) parse(name, from string, raw []byte) (Installation, error) {
	d, err := plugins.Parse(name, from, string(raw))
	return &pluginDefinition{Definition: d}, err
}

func (s *pluginStore) Read(t *templates.Template, path, text string) error {
	d, err := plugins.Parse(t.Name, path, text)
	if err != nil {
		return err
	}
	t.Describe(d.Description())
	t.Brings(s, slices.DeleteFunc([]string{d.AccountOf}, func(of string) bool { return of == "" })...)
	t.Brings(formOf(Datasets), d.Datasets...)
	if d.HasItsOwnCommand() {
		t.Executables = []string{programs.Beside(path, d.Spec.Command)}
	}
	return nil
}

func (s *pluginStore) remove(l Layout, name string) error { return plugins.Delete(s.dir(l), name) }

func (s *pluginStore) installFix(name string) said.Text {
	return said.T(said.Cmd(s.name, "add", name))
}

func (s *pluginStore) deleted(_ *App, o definedByFile) said.Text {
	if x, ok := o.says().(*pluginDefinition); ok && x.AccountOf != "" {
		return said.T("Removed " + o.Name() + ", an account of " + x.AccountOf + ", and its credentials.")
	}
	return said.T("Removed " + o.Name() + ".")
}

func (s *pluginStore) inUse(g *graph, name string) error {
	var accounts []string
	for p := range installed[*Plugin](g) {
		if def := p.definedAs(); def != nil && def.AccountOf == name {
			accounts = append(accounts, p.name)
		}
	}
	if len(accounts) == 0 {
		return nil
	}
	return fmt.Errorf("%s has accounts (%s): remove them first", name, strings.Join(accounts, ", "))
}

func (o *CommandsOwn) AddPlugin(ctx context.Context, name, source string, replace bool, log io.Writer) (Defined, error) {
	return requested[Defined](ctx, o.Client, &defineAct{Store: Plugins.Name(), Name: name, From: plugins.File, Text: source, howDefined: howDefined{Replace: replace}}, log)
}

func (o *CommandsOwn) AddPluginFolder(ctx context.Context, name, dir string, replace bool, log io.Writer) (Defined, error) {
	return o.addFrom(ctx, Plugins, name, filepath.Join(dir, plugins.File), replace, log)
}
