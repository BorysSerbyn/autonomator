package engine

import (
	"context"
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Dataset struct {
	installedWith[datasetDefinition, *datasetDefinition]
	files value[datasetFiles]
}

type datasetFiles struct {
	in         datasets.Folder
	version    int
	unwritable string
}

func newDataset(name string) *Dataset {
	n := &Dataset{}
	n.store, n.name = Datasets, name
	return n
}

const datasetKey = "dataset:"

func (n *Dataset) Key() string           { return datasetKey + n.name }
func (*Dataset) called() string          { return "dataset" }
func (n *Dataset) Implies() desired.Says { return itself(n, false) }
func (*Dataset) dropLogs() error         { return nil }

func (n *Dataset) folder() datasets.Folder { return n.g.app.Layout.DatasetFiles(n.name) }

func (n *Dataset) checkFiles(context.Context, *App, dispatch.Job) (ownChange[*Dataset], error) {
	folder := n.folder()
	version, err := folder.Version()
	if err == nil {
		err = folder.Writable(version)
	}
	is := datasetFiles{in: folder, version: version}
	if err != nil {
		is.unwritable = err.Error()
	}
	return func(n *Dataset) error { return n.files.holds(is) }, nil
}

func (n *Dataset) judged(file fileSays[datasetDefinition], files *datasetFiles, hooks hooksGo) statustree.Verdict {
	v := file.judgedOf(n)
	v.DueACheck = files == nil
	if file.unusable == nil && files != nil {
		for _, p := range []*problem.Problem{files.ofAnotherVersion(file.def), files.cantBeWritten()} {
			if p != nil {
				v.Problems = append(v.Problems, blocks(n, *p))
			}
		}
	}
	return hooks.shownIn(v)
}

func (is *datasetFiles) ofAnotherVersion(def *datasetDefinition) *problem.Problem {
	if is.version == 0 || is.version == def.Version {
		return nil
	}
	return &problem.Problem{Severity: problem.Error,
		What: said.T(fmt.Sprintf("is version %d, but what's in it is version %d, and nothing converts it", def.Version, is.version)),
		Fix:  said.T(fmt.Sprintf("put its version %d back, or move what's in %s to %s, so that it fits", is.version, is.in.Of(is.version), is.in.Of(def.Version)))}
}

func (is *datasetFiles) cantBeWritten() *problem.Problem {
	if is.unwritable == "" {
		return nil
	}
	return &problem.Problem{Severity: problem.Error, What: said.T("can't be written to: " + is.unwritable), Fix: said.T("let the app write there")}
}

func (n *Dataset) described(is *statustree.Status, file fileSays[datasetDefinition], files *datasetFiles) DependencyFacts {
	v := DatasetFacts{Name: n.name, Trusted: file.unusable == nil, Changes: file.changes, Problems: problem.Reasons(statustree.Reaching(is))}
	if d := file.def; d != nil {
		v.FileFacts, v.Version, v.Kinds = fileFacts(d.File), d.Version, d.Kinds
	}
	if files != nil {
		v.Folder = string(files.in)
	}
	return DependencyFacts{Dataset: &v}
}

func (n *Dataset) view(users dependents) DatasetFacts {
	v := *whatItSays(n).Dataset
	v.Dependents = users.on(n)
	return v
}

type savedDataset struct{ savedInstallation }

func (n *Dataset) saved() any {
	if v := n.kept(); !v.empty() {
		return savedDataset{v}
	}
	return nil
}

func (n *Dataset) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedDataset](states, key)
	n.keep(v.savedInstallation)
	return err
}

type datasetAsked struct{ Name string }

func (c *Client) DatasetView(name string) (DatasetFacts, error) {
	return answered[DatasetFacts](c, &datasetAsked{name})
}

func (q *datasetAsked) answer(_ context.Context, g *graph) (any, error) {
	o, x, err := g.installationIn(Datasets, q.Name)
	if err != nil {
		return DatasetFacts{}, err
	}
	v := o.(*Dataset).view(g.dependents())
	v.Source = x.Source()
	return v, nil
}

type datasetsListed struct{}

func (c *Client) ListDatasets() (Listed[DatasetFacts], error) {
	return answered[Listed[DatasetFacts]](c, &datasetsListed{})
}

func (*datasetsListed) answer(_ context.Context, g *graph) (any, error) {
	users, out := g.dependents(), Listed[DatasetFacts]{Rows: []DatasetFacts{}}
	for n := range installed[*Dataset](g) {
		if n.defined() != nil {
			out.Rows = append(out.Rows, n.view(users))
		} else {
			out.Broken = append(out.Broken, notLoaded(n)...)
		}
	}
	return out, nil
}
