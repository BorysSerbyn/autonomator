package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"time"
)

type StateChange interface {
	Apply(g *graph) error
}

var stateChanges []StateChange

var applying sync.Mutex

func applyHere(a *App, c StateChange) error { return a.own(c.Apply) }

func (a *App) own(write func(g *graph) error) error {
	applying.Lock()
	defer applying.Unlock()
	st := a.state()
	st.g.judging.Lock()
	defer st.g.judging.Unlock()
	if err := write(st.g); err != nil {
		return err
	}
	st.g.refill()
	return st.save()
}

func (a *App) OwnState() {
	a.keeps = true
	if a.kept() != nil {
		return
	}
	a.keepState(func(a *App, c StateChange) error {
		if err := applyHere(a, c); err != nil {
			return err
		}
		return a.statusChanged()
	})
}

func (a *App) change(c StateChange) error {
	if st := a.kept(); st != nil {
		return st.keep(a, c)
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
	if st := a.kept(); st != nil {
		out, err := q.answer(ctx, st.g)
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
