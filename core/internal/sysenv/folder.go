package sysenv

import (
	"context"
	"os"

	"golang.org/x/sync/singleflight"
)

var stat = os.Stat

var looking singleflight.Group

func IsFolder(ctx context.Context, path string) (bool, error) {
	select {
	case looked := <-looking.DoChan(path, func() (any, error) {
		info, err := stat(path)
		return err == nil && info.IsDir(), nil
	}):
		return looked.Val.(bool), nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}
