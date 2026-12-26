package plugins

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func Stage(dir, name string) (string, error) {
	return stage(dir, name, func(string) error { return nil })
}

func StageFolder(dir, name, src string) (string, error) {
	src, err := filepath.EvalSymlinks(src)
	if err != nil {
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

func Staged(d Definition, staged string) (Definition, error) {
	return at(d.Name(), filepath.Join(staged, File), d.Source(), staged)
}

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
