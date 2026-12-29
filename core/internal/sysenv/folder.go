package sysenv

import (
	"context"
	"os"
)

func IsAFolder(ctx context.Context, path string) (is bool, err error) {
	answer := make(chan bool, 1)
	go func() {
		info, err := os.Stat(path)
		answer <- err == nil && info.IsDir()
	}()
	select {
	case is = <-answer:
		return is, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}
