package plugins

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func Stage(dir string, d Definition) (string, error) {
	return stage(dir, d.Name(), func(staged string) error {
		return os.WriteFile(filepath.Join(staged, File), []byte(d.Source()), 0o600)
	})
}

func StageFolder(dir, name, src string) (string, error) {
	src, err := filepath.Abs(src)
	if err != nil {
		return "", err
	}
	if src, err = filepath.EvalSymlinks(src); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(src, File)); err != nil {
		return "", fmt.Errorf("a plugin folder needs a %s: %w", File, err)
	}
	if _, err := readAt(name, src); err != nil {
		return "", err
	}
	return stage(dir, name, func(staged string) error {
		if err := copyTree(src, staged); err != nil {
			return fmt.Errorf("copy %s: %w", src, err)
		}
		return nil
	})
}

func stage(dir, name string, fill func(staged string) error) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	staged, err := os.MkdirTemp(dir, "."+name+"-")
	if err != nil {
		return "", err
	}
	if err := fill(staged); err != nil {
		_ = os.RemoveAll(staged)
		return "", err
	}
	return staged, nil
}

func Staged(name, staged string) (Definition, error) { return readAt(name, staged) }

func Write(dir string, d Definition, staged string) error {
	return programs.Place(staged, dir, d.Name(), File, []byte(d.Source()))
}

func Delete(dir, name string) error { return programs.Remove(dir, name) }

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if rooted(link) || !insideDir(src, filepath.Join(filepath.Dir(rel), link)) {
				return fmt.Errorf("symlink %s points outside the folder (%s); replace it with a copy", rel, link)
			}
			return copyLink(path, link, target)
		case info.Mode().IsRegular():
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(target, b, info.Mode().Perm())
		}
		return nil
	})
}

func rooted(path string) bool {
	return filepath.IsAbs(path) || filepath.VolumeName(path) != "" || path != "" && strings.ContainsRune(pathSeparators, rune(path[0]))
}
