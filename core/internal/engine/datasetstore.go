package engine

import (
	"context"
	"io"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type datasetDefinition struct {
	datasets.Definition
	Approval trust.Approval
}

func (x *datasetDefinition) Store() Store                      { return Datasets }
func (x *datasetDefinition) Section() string                   { return Datasets.Name() }
func (x *datasetDefinition) secrets() []programs.Secret        { return nil }
func (x *datasetDefinition) turnOn(*App) (TurnOn, error)       { return TurnOn{}, nil }
func (x *datasetDefinition) approved() (trust.Approval, error) { return x.Approval, nil }

func (x *datasetDefinition) executables() map[string]string {
	if x.Migrate == "" {
		return nil
	}
	return map[string]string{x.Migrate: x.Checksum}
}

func (x *datasetDefinition) coming(*App) coming {
	n := newDataset(x.Name())
	return coming{Installation: x, says: func(_ context.Context, is *statustree.Status, _ []dependsOn) DependencyFacts {
		return n.described(is, fileSays[datasetDefinition]{def: x, unusable: notTrustedYet}, nil)
	}}
}

func approvedDataset(d datasets.Definition, err error) (Installation, error) {
	if err != nil {
		return nil, err
	}
	is := &trust.Dataset{Version: d.Version, Kinds: map[string]string{}, Migrate: d.Checksum, Description: programs.ChecksumText(d.Source())}
	for _, k := range d.Kinds {
		is.Kinds[k.Name] = programs.ChecksumText(strings.Join([]string{k.Path, k.KeptFor(), k.Schema}, "\n"))
	}
	return &datasetDefinition{d, trust.Approval{Dataset: is}}, nil
}

func (x *datasetDefinition) placed(l Layout, staged string) (Installation, error) {
	return approvedDataset(datasets.Placed(Datasets.folder(l), x.Definition, staged))
}

func (x *datasetDefinition) define(ctx context.Context, a *App, how howDefined, _ io.Writer) (Defined, error) {
	_, err := a.written(ctx, x, how.Staged, how.Replace)
	return Defined{Path: Datasets.file(a.Layout, x.Name())}, err
}

func (x *datasetDefinition) stage(l Layout) (string, error) {
	return datasets.Stage(Datasets.folder(l), x.Definition)
}

func (x *datasetDefinition) write(l Layout, staged string) error {
	return datasets.Write(Datasets.folder(l), x.Definition, staged)
}

type datasetStore struct{ place }

func (s *datasetStore) node(name string) definedByFile { return newDataset(name) }

func (s *datasetStore) read(l Layout, name string) (Definition, error) {
	return approvedDataset(datasets.ReadIn(s.dir(l), name))
}

func (s *datasetStore) parse(name, from string, raw []byte) (Installation, error) {
	d, err := datasets.Parse(name, from, string(raw))
	return &datasetDefinition{Definition: d}, err
}

func (s *datasetStore) Read(t *templates.Template, path, text string) error {
	d, err := datasets.Parse(t.Name, path, text)
	if err != nil {
		return err
	}
	t.Describe(d.Description())
	if d.Migrate != "" {
		t.Executables = []string{programs.Beside(path, d.Migrate)}
	}
	return nil
}

func (s *datasetStore) remove(l Layout, name string) error { return datasets.Delete(s.dir(l), name) }

func (s *datasetStore) deleted(a *App, o definedByFile) said.Text {
	return said.T("Removed the dataset " + o.Name() + ". What's in it stays in " + string(a.Layout.DatasetFiles(o.Name())) + ", and nothing deletes it any more when its time is over: delete that folder if you don't need it.")
}

func (s *datasetStore) inUse(g *graph, name string) error {
	o := g.at(s, name)
	if o == nil {
		return nil
	}
	if by := g.usersOf(o, nil); len(by) > 0 {
		return usedBy(o, by)
	}
	return nil
}
