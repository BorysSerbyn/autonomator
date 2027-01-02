package engine

import (
	"context"
	"errors"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
)

type Dataset struct {
	installedWith[datasetDefinition, *datasetDefinition]
	files  state.Value[datasetFiles]
	moving sync.Mutex
}

func newDataset(name string) *Dataset {
	n := &Dataset{}
	n.store, n.name = Datasets, name
	return n
}

const datasetKey = "dataset:"

func (n *Dataset) Key() string                { return datasetKey + n.name }
func (*Dataset) called() string               { return "dataset" }
func (n *Dataset) Implies() desired.Says      { return itself(n, false) }
func (*Dataset) dropLogs(w state.Write) error { return nil }

func (n *Dataset) folder() datasets.Folder { return n.g.app.Layout.DatasetFiles(n.name) }

func (n *Dataset) judgedToRead(file fileSays[datasetDefinition], files *datasetFiles, hooks hooksGo) statustree.Verdict {
	v := file.judgedOf(n)
	v.DueACheck = files == nil
	if file.unusable == nil && files != nil {
		var why *problem.Problem
		if why, v.DueACheck = files.keepsItFromUse(file.def.Definition); why != nil && (!why.Quiet || len(problem.Errors(hooks.problems)) == 0) {
			v.Problems = append(v.Problems, unusable(n, *why))
		}
	}
	return v
}

func (n *Dataset) judged(file fileSays[datasetDefinition], files *datasetFiles, hooks hooksGo) statustree.Verdict {
	v := n.judgedToRead(file, files, hooks)
	if file.unusable == nil && files != nil {
		for _, p := range []*problem.Problem{files.cantBeWritten(), files.setAside(n.name)} {
			if p != nil {
				v.Problems = append(v.Problems, unusable(n, *p))
			}
		}
	}
	return hooks.shownIn(v)
}

func (n *Dataset) usable() (*datasetDefinition, error) { return n.usableAs(verdictNow(n)) }

func (n *Dataset) readable() (*datasetDefinition, error) {
	if def, err := n.usableAs(n.judgedToRead(evaluating.Now(n.file), n.files.Load(), hooksGo{})); err == nil {
		return def, nil
	}
	return n.usable()
}

func (n *Dataset) usableAs(v statustree.Verdict) (*datasetDefinition, error) {
	for _, p := range problem.Errors(v.Problems) {
		return nil, p.Err()
	}
	def := n.definition.Load()
	if !v.Checked() || def == nil {
		return nil, errors.New("the dataset " + n.name + " hasn't been looked through yet: try again")
	}
	return def, nil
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

func (n *Dataset) saved() any {
	if v := n.kept(); !v.empty() {
		return v
	}
	return nil
}

func (n *Dataset) restore(w state.Write, states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedInstallation](states, key)
	n.keep(w, v)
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
