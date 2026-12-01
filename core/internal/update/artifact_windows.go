package update

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/BorysSerbyn/process-automator/core/internal/product"
)

// AssetName is the release artifact for this platform: the app's files,
// zipped, for amd64 only (Windows on Arm runs it under emulation).
func AssetName(version string) (string, error) {
	return product.Folder + "-" + version + "-windows-amd64.zip", nil
}

// InstallerName is the installer script inside an artifact, next to its
// templates (share/<Folder>).
const InstallerName = "install-app.ps1"

// InstallerCommand runs an installer script with args, through PowerShell.
func InstallerCommand(ctx context.Context, script string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "powershell.exe",
		append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script}, args...)...)
}

func unpack(archive, dir string) error { return unzip(archive, dir) }

// verifyApp has nothing beyond the checksum to check on Windows: releases
// aren't signed.
func verifyApp(context.Context, string, string) error { return nil }

// unzip unpacks a .zip into dir: files and folders only, all inside dir.
func unzip(archive, dir string) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	for _, f := range r.File {
		name := filepath.Clean(filepath.FromSlash(f.Name))
		if !filepath.IsLocal(name) {
			return fmt.Errorf("unsafe path %q", f.Name)
		}
		target := filepath.Join(dir, name)
		switch mode := f.Mode(); {
		case mode.IsDir():
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case mode.IsRegular():
			if err := unzipFile(f, target); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%q: only files and folders are expected", f.Name)
		}
	}
	return nil
}

func unzipFile(f *zip.File, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, maxDownload))
	return errors.Join(err, out.Close())
}
