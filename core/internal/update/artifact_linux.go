package update

import (
	"context"
	"runtime"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func AssetName(version string) (string, error) {
	return product.Folder + "-" + version + "-linux-" + runtime.GOARCH + ".tar.gz", nil
}

func unpack(archive, dir string) error { return untarGz(archive, dir) }

func verifyApp(context.Context, string, string) error { return nil }
