package engine

import (
	"context"
	"encoding/json"
	"reflect"
	"time"
)

type followable interface {
	follow(ctx context.Context, args map[string]any, send func(part any, why error) error) error
}

type followers interface {
	followedBy(of ...string) (next <-chan struct{}, noMore func())
}

type followed[V, Q, Part any] struct {
	by   followers
	what []string
	last func() (is V, known bool)
	now  func() (V, error)
	part func(V, Q) (Part, error)
	pace time.Duration
}

func (f *followed[V, Q, Part]) partNow(which Q) (part Part, err error) {
	is, err := f.now()
	if err != nil {
		return part, err
	}
	return f.part(is, which)
}

type message[Part any] struct {
	is  Part
	why string
}

func (f *followed[V, Q, Part]) shown(which Q) (to message[Part], err error) {
	is, known := f.last()
	if known {
		to.is, err = f.part(is, which)
	} else {
		to.is, err = f.partNow(which)
	}
	if err != nil {
		to = message[Part]{why: err.Error()}
	}
	return to, err
}

func (f *followed[V, Q, Part]) follow(ctx context.Context, args map[string]any, send func(part any, why error) error) error {
	which := argsOf[Q](args)
	next, noMore := f.by.followedBy(f.what...)
	defer noMore()
	var last message[Part]
	for {
		if now, why := f.shown(which); !reflect.DeepEqual(now, last) {
			if err := send(now.is, why); err != nil {
				return err
			}
			last = now
			select {
			case <-ctx.Done():
			case <-time.After(f.pace):
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-next:
		}
	}
}

func neverKept[V any]() (is V, known bool) { return is, false }

func allOfIt[V any](is V, _ struct{}) (V, error) { return is, nil }

func argsOf[Q any](args map[string]any) (q Q) {
	if raw, err := json.Marshal(args); err == nil {
		_ = json.Unmarshal(raw, &q)
	}
	return q
}

func argsFor(q any) (args map[string]any) {
	if raw, err := json.Marshal(q); err == nil {
		_ = json.Unmarshal(raw, &args)
	}
	return args
}
