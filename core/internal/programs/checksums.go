package programs

import (
	"io/fs"
	"os"
	"path/filepath"
)

type Checksums struct{ taken []summed }

type summed struct {
	file fs.FileInfo
	sum  string
}

func (c *Checksums) Of(path string) (string, error) {
	now, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !now.Mode().IsRegular() {
		return "", &fs.PathError{Op: "read", Path: path, Err: fs.ErrInvalid}
	}
	for _, t := range c.taken {
		if os.SameFile(t.file, now) && t.file.Size() == now.Size() && t.file.ModTime().Equal(now.ModTime()) {
			return t.sum, nil
		}
	}
	sum, err := Checksum(path)
	if err == nil {
		c.taken = append(c.taken, summed{now, sum})
	}
	return sum, err
}

func (c *Checksums) Folder(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Type().IsRegular() {
			_, _ = c.Of(filepath.Join(dir, e.Name()))
		}
	}
}
