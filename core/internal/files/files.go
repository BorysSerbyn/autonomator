package files

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

type Cache struct {
	mu    sync.Mutex
	read  map[string]text
	sums  map[string]sum
	lists map[string]list
}

type text struct {
	raw  []byte
	hash string
	err  error
}

type sum struct {
	hash string
	err  error
}

type list struct {
	folders, files []string
	err            error
}

func New() *Cache { return &Cache{} }

func (c *Cache) Read(path string) (raw []byte, hash string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.read[path]
	if !ok {
		t.raw, t.err = os.ReadFile(path)
		if t.err == nil {
			t.hash = Hash(t.raw)
		}
		c.read = put(c.read, path, t)
	}
	return t.raw, t.hash, t.err
}

func (c *Cache) Sum(path string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.sums[path]
	if !ok {
		s.hash, s.err = fileHash(path)
		c.sums = put(c.sums, path, s)
	}
	return s.hash, s.err
}

func (c *Cache) Folders(dir string) ([]string, error) {
	l := c.listed(dir)
	return slices.Clone(l.folders), l.err
}

func (c *Cache) Files(dir string) ([]string, error) {
	l := c.listed(dir)
	return slices.Clone(l.files), l.err
}

func (c *Cache) ReadFile(path string) ([]byte, error) {
	raw, _, err := c.Read(path)
	return raw, err
}

func (c *Cache) listed(dir string) list {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.lists[dir]
	if !ok {
		l = listing(dir)
		c.lists = put(c.lists, dir, l)
	}
	return l
}

func (c *Cache) Drop(paths ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range paths {
		p = filepath.Clean(p)
		under := func(path string) bool { return path == p || strings.HasPrefix(path, p+string(filepath.Separator)) }
		dropWhere(c.read, under)
		dropWhere(c.sums, under)
		dropWhere(c.lists, func(dir string) bool { return under(dir) || strings.HasPrefix(p, dir+string(filepath.Separator)) })
	}
}

func (c *Cache) Put(path string, raw []byte) {
	c.Drop(path)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.read = put(c.read, filepath.Clean(path), text{raw: raw, hash: Hash(raw)})
}

func (c *Cache) Holds(path string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	path = filepath.Clean(path)
	if t, ok := c.read[path]; ok {
		raw, err := os.ReadFile(path)
		return (err == nil) == (t.err == nil) && (err != nil || Hash(raw) == t.hash)
	}
	if s, ok := c.sums[path]; ok {
		hash, err := fileHash(path)
		return (err == nil) == (s.err == nil) && hash == s.hash
	}
	_, err := os.Stat(path)
	l, ok := c.lists[filepath.Dir(path)]
	return ok && err != nil && !slices.Contains(l.files, filepath.Base(path)) && !slices.Contains(l.folders, filepath.Base(path))
}

func (c *Cache) DropAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.read, c.sums, c.lists = nil, nil, nil
}

func Hash(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

func put[V any](m map[string]V, key string, v V) map[string]V {
	if m == nil {
		m = map[string]V{}
	}
	m[key] = v
	return m
}

func dropWhere[V any](m map[string]V, drop func(path string) bool) {
	for path := range m {
		if drop(path) {
			delete(m, path)
		}
	}
}

func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", &os.PathError{Op: "read", Path: path, Err: os.ErrInvalid}
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func listing(dir string) list {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return list{}
	}
	l := list{err: err}
	for _, e := range entries {
		switch {
		case strings.HasPrefix(e.Name(), "."):
		case e.IsDir():
			l.folders = append(l.folders, e.Name())
		case e.Type().IsRegular():
			l.files = append(l.files, e.Name())
		}
	}
	return l
}
