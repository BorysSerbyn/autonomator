package engine

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
)

func (g *graph) usableDataset(ctx context.Context, name string) (*Dataset, *datasetDefinition, error) {
	n, is := g.at(Datasets, name).(*Dataset)
	if !is {
		return nil, nil, g.missing(Datasets, name)
	}
	if n.files.Load() == nil {
		_ = g.run(ctx, n.check())
	}
	def, err := n.usable()
	return n, def, err
}

func (n *Dataset) usable() (*datasetDefinition, error) {
	file, files := evaluating.Now(n.file), n.files.Load()
	if file.unusable != nil {
		return nil, blocks(n, *file.unusable).Err()
	}
	if files == nil {
		return nil, errors.New("the dataset " + n.name + " hasn't been looked at yet: try again")
	}
	if p := files.ofAnotherVersion(file.def); p != nil {
		return nil, blocks(n, *p).Err()
	}
	return file.def, nil
}

type datasetFilesListed struct{ Dataset, Like string }

func (c *Client) ListDatasetFiles(dataset, like string) ([]datasets.Entry, error) {
	return answered[[]datasets.Entry](c, &datasetFilesListed{dataset, like})
}

func (q *datasetFilesListed) answer(ctx context.Context, g *graph) (any, error) {
	n, def, err := g.usableDataset(ctx, q.Dataset)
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
	n, def, err := g.usableDataset(ctx, q.Dataset)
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
	n, def, err := g.usableDataset(ctx, x.Dataset)
	if err != nil {
		return nil, err
	}
	if _, err := def.Fits(x.File, x.Content); err != nil {
		return nil, err
	}
	defer func() { _ = g.run(ctx, n.check()) }()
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
	n, def, err := g.usableDataset(ctx, x.Dataset)
	if err != nil {
		return nil, err
	}
	defer func() { _ = g.run(ctx, n.check()) }()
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
	return c.move()
}
