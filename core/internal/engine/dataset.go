package engine

import (
	"context"
	"errors"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type Dataset struct {
	installedWith[datasetDefinition, *datasetDefinition]
	files   value[datasetFiles]
	letInBy value[datasets.Definition]
	moving  sync.Mutex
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

func (n *Dataset) whatItHolds(file fileSays[datasetDefinition], files *datasetFiles, letInBy *datasets.Definition, hooks hooksGo) statustree.Verdict {
	v := file.judgedOf(n)
	v.DueACheck = files == nil
	if file.unusable == nil && files != nil {
		is := files.standsWith(file.def.Definition, letInBy)
		v.DueACheck = is.unlooked
		if p := is.inTheWay; p != nil && (p.Severity == problem.Error || problem.Blocking(hooks.problems) == nil) {
			v.Problems = append(v.Problems, blocks(n, *p))
		}
	}
	return v
}

func (n *Dataset) judged(file fileSays[datasetDefinition], files *datasetFiles, letInBy *datasets.Definition, hooks hooksGo) statustree.Verdict {
	v := n.whatItHolds(file, files, letInBy, hooks)
	if file.unusable == nil && files != nil {
		if p := files.cantBeWritten(); p != nil {
			v.Problems = append(v.Problems, blocks(n, *p))
		}
		if p := files.setAside(n.name); p != nil {
			about := blocks(n, *p)
			about.Blocks = false
			v.Problems = append(v.Problems, about)
		}
	}
	return hooks.shownIn(v)
}

func (n *Dataset) usable() (*datasetDefinition, error) {
	v := verdictNow(n)
	if p := problem.Blocking(v.Problems); p != nil {
		return nil, p.Err()
	}
	def := n.definition.Load()
	if !v.Checked() || def == nil {
		return nil, errors.New("the dataset " + n.name + " hasn't been looked through yet: try again")
	}
	return def, nil
}

func (n *Dataset) readable() (*datasetDefinition, error) {
	file := evaluating.Now(n.file)
	if v := n.whatItHolds(file, n.files.Load(), n.letInBy.Load(), hooksGo{}); v.Checked() && problem.Blocking(v.Problems) == nil {
		return file.def, nil
	}
	return n.usable()
}

func (n *Dataset) described(is *statustree.Status, file fileSays[datasetDefinition], files *datasetFiles) DependencyFacts {
	v := DatasetFacts{Name: n.name, Trusted: file.unusable == nil, Changes: file.changes, Problems: problem.Reasons(statustree.Reaching(is))}
	if d := file.def; d != nil {
		v.FileFacts, v.Version, v.Kinds = fileFacts(d.File), d.Version, d.Kinds
		if d.Migrate != "" {
			v.Migrate = &ScriptFacts{d.Migrate, d.Checksum}
		}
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

type savedDataset struct {
	savedInstallation
	LetInBy string `json:"letInBy,omitempty"`
}

func (n *Dataset) saved() any {
	v := savedDataset{savedInstallation: n.kept()}
	if by := n.letInBy.Load(); by != nil {
		v.LetInBy = by.Source()
	}
	if v.empty() && v.LetInBy == "" {
		return nil
	}
	return v
}

func (n *Dataset) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedDataset](states, key)
	n.keep(v.savedInstallation)
	n.letInBy.Store(nil)
	if by, unread := datasets.Parse(n.name, datasets.File, v.LetInBy); unread == nil {
		n.letInBy.Store(&by)
	}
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
