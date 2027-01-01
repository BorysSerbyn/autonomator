package engine

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
)

func (g *graph) datasetNamed(name string) (*Dataset, error) {
	if n, is := g.at(Datasets, name).(*Dataset); is {
		return n, nil
	}
	return nil, g.missing(Datasets, name)
}

func (g *graph) datasetToRead(ctx context.Context, name string) (*Dataset, *datasetDefinition, error) {
	n, err := g.datasetNamed(name)
	if err != nil {
		return nil, nil, err
	}
	def, err := n.readable()
	if err != nil {
		_ = g.says(ctx, aCheck.to(n))
		def, err = n.readable()
	}
	return n, def, err
}

func (g *graph) datasetToChange(ctx context.Context, name string) (*Dataset, *datasetDefinition, error) {
	n, err := g.datasetNamed(name)
	if err != nil {
		return nil, nil, err
	}
	if _, err := n.usable(); err != nil {
		g.looksWhileItActs(ctx, []thing{n}, func() bool { return verdictNow(n).Checked() }, func() {})
	}
	def, err := n.usable()
	return n, def, err
}

type datasetFilesListed struct{ Dataset, Like string }

func (c *Client) ListDatasetFiles(dataset, like string) ([]datasets.Entry, error) {
	return answered[[]datasets.Entry](c, &datasetFilesListed{dataset, like})
}

func (q *datasetFilesListed) answer(ctx context.Context, g *graph) (any, error) {
	n, def, err := g.datasetToRead(ctx, q.Dataset)
	if err != nil {
		return nil, err
	}
	return n.folder().List(def.Definition, q.Like)
}

type datasetFileRead struct{ Dataset, File string }

func (c *Client) ReadDatasetFile(dataset, file string) ([]byte, error) {
	return answered[[]byte](c, &datasetFileRead{dataset, file})
}

func (q *datasetFileRead) answer(ctx context.Context, g *graph) (any, error) {
	n, def, err := g.datasetToRead(ctx, q.Dataset)
	if err != nil {
		return nil, err
	}
	return n.folder().Read(def.Definition, q.File)
}

type datasetWriteAct struct {
	Dataset, File string
	Content       []byte
}

func (c *Client) WriteDatasetFile(ctx context.Context, dataset, file string, content []byte) error {
	if err := datasets.CheckSize(int64(len(content))); err != nil {
		return fmt.Errorf("%s %w", file, err)
	}
	_, err := requested[any](ctx, c, &datasetWriteAct{dataset, file, content}, io.Discard)
	return err
}

func (x *datasetWriteAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	g := d.live
	_ = g.settle(ctx)
	n, def, err := g.datasetToChange(ctx, x.Dataset)
	if err != nil {
		return nil, err
	}
	if _, err := def.Fits(x.File, x.Content); err != nil {
		return nil, err
	}
	defer func() { _ = g.followsForAMinute(ctx, changedOutside.to(n)) }()
	in := n.folder()
	staged, err := in.Stage(x.Content)
	if err != nil {
		return nil, err
	}
	defer in.Unstage(staged)
	return nil, g.writer.applyFor(ctx, &datasetFileMoved{n, def, func() error { return in.Place(def.Definition, x.File, staged) }})
}

type datasetDeleteAct struct{ Dataset, File string }

func (c *Client) DeleteDatasetFile(ctx context.Context, dataset, file string) error {
	_, err := requested[any](ctx, c, &datasetDeleteAct{dataset, file}, io.Discard)
	return err
}

func (x *datasetDeleteAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	g := d.live
	_ = g.settle(ctx)
	n, def, err := g.datasetToChange(ctx, x.Dataset)
	if err != nil {
		return nil, err
	}
	defer func() { _ = g.followsForAMinute(ctx, changedOutside.to(n)) }()
	return nil, g.writer.applyFor(ctx, &datasetFileMoved{n, def, func() error { return n.folder().Delete(def.Definition, x.File) }})
}

type datasetFileMoved struct {
	in   *Dataset
	by   *datasetDefinition
	move func() error
}

func (c *datasetFileMoved) apply(*graph) error {
	if def, err := c.in.usable(); err != nil {
		return err
	} else if !evaluating.Same(def, c.by) {
		return errors.New("the dataset " + c.in.name + " changed meanwhile: try again")
	}
	return c.in.moves(c.move)
}
