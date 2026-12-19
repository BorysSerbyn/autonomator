package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type StateChange interface {
	Apply(g *graph) error
}

type nodesChange interface {
	changed(g *graph) []statustree.Node
}

type reading interface {
	nodesChange
	unchanged(g *graph) bool
}

type record interface {
	StateChange
	bookkeeping() bool
}

type changing func(g *graph) error

func (c changing) Apply(g *graph) error { return c(g) }

func (g *graph) apply(c StateChange) error {
	after, err := g.applied(c)
	if after != nil {
		after()
	}
	return err
}

func (g *graph) applied(c StateChange) (after func(), err error) {
	g.judging.Lock()
	defer g.judging.Unlock()
	r, reads := c.(reading)
	same := reads && r.unchanged(g)
	if err := c.Apply(g); err != nil {
		return nil, err
	}
	var changed []string
	if nc, ok := c.(nodesChange); ok {
		for _, n := range nc.changed(g) {
			changed = append(changed, statustree.Key(n))
		}
	}
	if !same {
		err = g.save()
		var unsaved string
		if err != nil {
			unsaved = err.Error()
		}
		g.top().saving(savingState, unsaved)
	}
	if r, ok := c.(record); ok && r.bookkeeping() || g.afterChange == nil {
		return nil, err
	}
	return func() { g.afterChange(changed, same) }, err
}

func (g *graph) onEachChange(after func(changed []string, same bool), told func(ctx context.Context) error, acting func(ctx context.Context, x any, log io.Writer) (any, error)) {
	g.judging.Lock()
	defer g.judging.Unlock()
	g.afterChange, g.told, g.acting = after, told, acting
}

func (a *App) change(c StateChange) error {
	_, err := answered[any](a, c)
	return err
}

func kindOf(v any) string { return reflect.TypeOf(v).Elem().Name() }

var requests []any

func requestOf(args map[string]any) (any, error) {
	kind, _ := args["kind"].(string)
	for _, k := range requests {
		if kindOf(k) == kind {
			made := reflect.New(reflect.TypeOf(k).Elem()).Interface()
			raw, err := json.Marshal(args["fields"])
			if err != nil {
				return made, err
			}
			return made, json.Unmarshal(raw, made)
		}
	}
	return nil, fmt.Errorf("the daemon doesn't know %q", kind)
}

func (a *App) request(ctx context.Context, x any, log io.Writer) (json.RawMessage, error) {
	fields, err := json.Marshal(x)
	if err != nil {
		return nil, err
	}
	return a.askFor(ctx, askDaemon, map[string]any{"kind": kindOf(x), "fields": json.RawMessage(fields)}, log)
}

type question interface {
	answer(ctx context.Context, g *graph) (any, error)
}

var answerWait = 10 * time.Second

func answered[T any](a *App, x any) (T, error) {
	ctx, cancel := context.WithTimeout(context.Background(), answerWait)
	defer cancel()
	return requested[T](ctx, a, x, io.Discard)
}

func requested[T any](ctx context.Context, a *App, x any, log io.Writer) (T, error) {
	var v T
	if a.graph != nil {
		out, err := a.graph.answer(ctx, x, log)
		if out != nil {
			v = out.(T)
		}
		return v, err
	}
	raw, err := a.request(ctx, x, log)
	if err != nil {
		return v, err
	}
	return v, json.Unmarshal(raw, &v)
}

func (g *graph) answer(ctx context.Context, x any, log io.Writer) (any, error) {
	switch x := x.(type) {
	case StateChange:
		return nil, g.apply(x)
	case question:
		return x.answer(ctx, g)
	}
	g.judging.Lock()
	acting := g.acting
	g.judging.Unlock()
	if acting == nil {
		return nil, fmt.Errorf("only the daemon does %s", kindOf(x))
	}
	return acting(ctx, x, log)
}

func first[T any](vs []T, err error) (T, error) {
	var none T
	if err != nil || len(vs) == 0 {
		return none, err
	}
	return vs[0], nil
}
