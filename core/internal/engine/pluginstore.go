package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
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

func (x *pluginDefinition) define(ctx context.Context, a *App, staged string, replace bool) (Defined, error) {
	return Defined{Path: Plugins.file(a.Layout, x.Name())}, a.written(ctx, x, staged, replace)
}

func (x *pluginDefinition) stage(l Layout) (string, error) {
	return plugins.Stage(Plugins.folder(l), x.Definition)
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

func (s *pluginStore) remove(l Layout, name string) error { return plugins.Delete(s.dir(l), name) }

func (s *pluginStore) installFix(name string) said.Text {
	return said.T(said.Cmd(s.name, "add", name))
}

func (s *pluginStore) deleted(_ *App, o UserDefined) said.Text {
	if x, ok := o.defined().(*pluginDefinition); ok && x.AccountOf != "" {
		return said.T("Removed " + o.Name() + ", an account of " + x.AccountOf + ", and its credentials.")
	}
	return said.T("Removed " + o.Name() + ".")
}

type pluginAddAct struct {
	Name, Source string
	Staged       string
	Replace      bool
}

type PluginAdded struct {
	Plugin PluginFacts   `json:"plugin"`
	Trial  plugins.Trial `json:"trial"`
}

func (o *CommandsOwn) AddPlugin(ctx context.Context, name, source string, replace bool, log io.Writer) (PluginAdded, error) {
	return requested[PluginAdded](ctx, o.Client, &pluginAddAct{Name: name, Source: source, Replace: replace}, log)
}

func (o *CommandsOwn) AddPluginFolder(ctx context.Context, name, dir string, replace bool, log io.Writer) (PluginAdded, error) {
	if err := o.stagingAllowed(); err != nil {
		return PluginAdded{}, err
	}
	staged, err := plugins.StageFolder(Plugins.folder(o.Layout), name, dir)
	if err != nil {
		return PluginAdded{}, err
	}
	defer func() { _ = os.RemoveAll(staged) }()
	return requested[PluginAdded](ctx, o.Client, &pluginAddAct{Name: name, Staged: staged, Replace: replace}, log)
}

func (a *App) addPlugin(ctx context.Context, x pluginAddAct, log io.Writer) (added PluginAdded, err error) {
	if err := installation.Nameable("a plugin", x.Name); err != nil && a.graph.at(Plugins, x.Name) == nil {
		return added, err
	}
	dir := Plugins.folder(a.Layout)
	_ = a.graph.settle(ctx)
	if why := a.graph.nameTaken(Plugins, x.Name); !x.Replace && !why.IsZero() {
		return added, said.Errorf("%s: use --replace to replace it", why)
	}
	if x.Staged == "" {
		written, err := plugins.Parse(x.Name, Plugins.file(a.Layout, x.Name), x.Source)
		if err != nil {
			return added, err
		}
		if x.Staged, err = plugins.Stage(dir, written); err != nil {
			return added, err
		}
		defer func() { _ = os.RemoveAll(x.Staged) }()
	} else if !stagedFor(dir, x.Name, x.Staged) {
		return added, fmt.Errorf("%s isn't a folder staged for %s", x.Staged, x.Name)
	}
	staged, err := plugins.Staged(x.Name, x.Staged)
	if err != nil {
		return added, err
	}
	tried := staged.Plugin()
	switch {
	case !tried.Stopped.IsZero():
		return added, &said.Error{Text: tried.Stopped}
	case tried.AccountOf != "" && !a.graph.pluginNamed(tried.AccountOf).stopped().IsZero():
		return added, &said.Error{Text: a.graph.pluginNamed(tried.AccountOf).stopped()}
	case tried.AccountOf == "":
		fmt.Fprintf(log, "Trying %s: starting it, MCP handshake, listing its tools…\n", x.Name)
		if added.Trial, err = a.Plugins.Try(ctx, tried, tried.HasItsOwnCode()); err != nil {
			return added, fmt.Errorf("trial failed, nothing added: %w", err)
		}
	case !plugins.SignsIn(tried.Spec):
		return added, fmt.Errorf("%s has no credentials of its own: an account of it would be the same server again", tried.AccountOf)
	default:
		added.Trial.NeedsSignIn = true
	}
	placed, err := approvedPlugin(plugins.Placed(dir, staged, x.Staged))
	if err != nil {
		return added, err
	}
	if err := a.written(ctx, placed, x.Staged, x.Replace && a.graph.at(Plugins, x.Name) != nil); err != nil {
		return added, err
	}
	p := a.graph.pluginNamed(x.Name)
	if err := a.trustAsAdded(p, placed); err != nil {
		return added, err
	}
	added.Plugin = p.view(a, dependents{})
	return added, nil
}

func (a *App) trustAsAdded(p *Plugin, x Installation) error {
	ap, err := x.approved()
	if err != nil {
		return err
	}
	return a.trustWith(map[string]trust.Approval{p.Key(): ap})
}

func withoutAccounts(g *graph, s Store, name string) error {
	if s != Plugins {
		return nil
	}
	var accounts []string
	for _, p := range installed[*Plugin](g) {
		if def := p.definition.Load(); def != nil && def.AccountOf == name {
			accounts = append(accounts, p.name)
		}
	}
	if len(accounts) == 0 {
		return nil
	}
	return fmt.Errorf("%s has accounts (%s): remove them first", name, strings.Join(accounts, ", "))
}
