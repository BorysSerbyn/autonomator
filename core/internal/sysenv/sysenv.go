package sysenv

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

func LoginShellPath() (string, error) { return loginShellPath() }

func UseLoginShellPath(shellPath string) error {
	return os.Setenv("PATH", mergePath(os.Getenv("PATH"), shellPath))
}

func SaveLoginShellPath(cache string) error {
	shellPath, err := loginShellPath()
	if err == nil {
		err = UseLoginShellPath(shellPath)
	}
	return errors.Join(err, atomicfile.Write(cache, []byte(shellPath)))
}

func UseSavedLoginShellPath(cache string, resolve bool) error {
	b, err := os.ReadFile(cache)
	switch {
	case err == nil:
		return os.Setenv("PATH", mergePath(os.Getenv("PATH"), strings.TrimSpace(string(b))))
	case errors.Is(err, fs.ErrNotExist) && resolve:
		return SaveLoginShellPath(cache)
	case errors.Is(err, fs.ErrNotExist):
		return nil
	default:
		return err
	}
}

func mergePath(current, extra string) string {
	seen := map[string]bool{}
	var out []string
	for _, p := range append(filepath.SplitList(current), filepath.SplitList(extra)...) {
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return strings.Join(out, string(os.PathListSeparator))
}
