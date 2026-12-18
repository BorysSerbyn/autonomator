package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"time"
)

type StateChange interface {
	Apply(g *graph) error
}

var stateChanges []StateChange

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
	g.refill()
	return g.afterChange, g.save()
}

func (g *graph) onEachChange(after func()) {
	g.judging.Lock()
	defer g.judging.Unlock()
	g.afterChange = after
}

func (a *App) change(c StateChange) error {
	if a.graph != nil {
		return a.graph.apply(c)
	}
	return a.sendChange(c)
}

func kindOf(v any) string { return reflect.TypeOf(v).Elem().Name() }

func decoded[T any](known []T, args map[string]any, field string) (T, error) {
	kind, _ := args["kind"].(string)
	for _, k := range known {
		if kindOf(k) == kind {
			made := reflect.New(reflect.TypeOf(k).Elem()).Interface().(T)
			raw, err := json.Marshal(args[field])
			if err != nil {
				return made, err
			}
			return made, json.Unmarshal(raw, made)
		}
	}
	var none T
	return none, fmt.Errorf("the daemon doesn't know %q", kind)
}

func changeOf(args map[string]any) (StateChange, error) { return decoded(stateChanges, args, "change") }

type question interface {
	answer(ctx context.Context, g *graph) (any, error)
}

var questions []question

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
		if err != nil {
			return v, err
		}
		return out.(T), nil
	}
	raw, err := a.sendQuestion(ctx, kindOf(q), q)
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

func questionOf(args map[string]any) (question, error) { return decoded(questions, args, "question") }

func (a *App) sendChange(c StateChange) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), answerWait)
	defer cancel()
	_, err = a.askFor(ctx, askApply, map[string]any{"kind": kindOf(c), "change": json.RawMessage(raw)})
	return err
}

func (a *App) sendQuestion(ctx context.Context, kind string, q question) (json.RawMessage, error) {
	raw, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	return a.askFor(ctx, askQuestion, map[string]any{"kind": kind, "question": json.RawMessage(raw)})
}
