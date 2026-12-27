package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
)

func (a *App) change(c Mutation) error { return a.graph.writer.applyAndAwait(context.Background(), c) }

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

type question interface {
	answer(ctx context.Context, g *graph) (any, error)
}
