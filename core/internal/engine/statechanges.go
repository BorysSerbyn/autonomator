package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"time"
)

func (a *App) change(c Mutation) error {
	_, err := requested[any](context.Background(), a, c, io.Discard)
	return err
}

func asApplied[M Mutation](a *App, m M) (M, error) {
	out, err := requested[M](context.Background(), a, m, io.Discard)
	if err != nil || reflect.ValueOf(out).IsNil() {
		return m, err
	}
	return out, nil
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
		out, err := a.graph.loop.answer(ctx, x, log)
		if out != nil {
			v = out.(T)
		}
		return v, err
	}
	if _, asks := x.(question); !asks {
		defer a.files.DropAll()
	}
	raw, err := a.request(ctx, x, log)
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
