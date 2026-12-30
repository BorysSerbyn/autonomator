package sysenv

import (
	"context"
	"errors"
	"os"
	"time"
)

func IsAFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

var ErrNotAsked = errors.New("it's no longer asked for")

func WhileAsked[T any](ctx context.Context, look func() T, stillAsked func() bool) (is T, err error) {
	answer := make(chan T, 1)
	go func() { answer <- look() }()
	for {
		select {
		case is = <-answer:
			return is, nil
		case <-ctx.Done():
			return is, ctx.Err()
		case <-time.After(time.Second):
			if !stillAsked() {
				return is, ErrNotAsked
			}
		}
	}
}
