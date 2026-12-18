package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"time"
)

type StateChange interface {
	Apply(g *graph) error
}

type changing func(g *graph) error

func (c changing) Apply(g *graph) error { return c(g) }

func (g *graph) apply(c StateChange) error {
	after, err := g.applied(c)
	if err == nil && after != nil {
		after()
	}
	return err
}

func (g *graph) applied(c StateChange) (after func(), err error) {
	g.judging.Lock()
	defer g.judging.Unlock()
	if err := c.Apply(g); err != nil {
		return nil, err
	}
	return g.afterChange, g.save()
}

func (g *graph) onEachChange(after func(), told func(ctx context.Context) error) {
	g.judging.Lock()
	defer g.judging.Unlock()
	g.afterChange, g.told = after, told
}

func (a *App) change(c StateChange) error {
	if a.graph != nil {
		return a.graph.apply(c)
	}
	ctx, cancel := context.WithTimeout(context.Background(), answerWait)
	defer cancel()
	_, err := a.request(ctx, c, io.Discard)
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

func answered[T any](a *App, q question) (T, error) {
	ctx, cancel := context.WithTimeout(context.Background(), answerWait)
	defer cancel()
	return answeredBy[T](ctx, a, q)
}

func answeredBy[T any](ctx context.Context, a *App, q question) (T, error) {
	var v T
	if a.graph != nil {
		out, err := q.answer(ctx, a.graph)
		if out != nil {
			v = out.(T)
		}
		return v, err
	}
	raw, err := a.request(ctx, q, io.Discard)
	if err != nil {
		return v, err
	}
	return v, json.Unmarshal(raw, &v)
}

func first[T any](vs []T, err error) (T, error) {
	var none T
	if err != nil || len(vs) == 0 {
		return none, err
	}
	return vs[0], nil
}
