package memory

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"


	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

const Global = ""

const globalFile = "_global.md"

type Memory struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Hook string `json:"routine,omitempty" desc:"Hook is the name of what it's for; empty for every one."`
}

type Store struct{ Dir string }

func (s Store) path(scope string) string {
	if scope == Global {
		return filepath.Join(s.Dir, globalFile)
	}
	return filepath.Join(s.Dir, scope+".md")
}

func ID(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:6]
}

func clean(text string) string { return strings.Join(strings.Fields(text), " ") }

func (s Store) List(scope string) ([]Memory, error) {
	f, err := os.Open(s.path(scope))
	if errors.Is(err, fs.ErrNotExist) {
		return []Memory{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	out := []Memory{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if text, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "- "); ok {
			if text = clean(text); text != "" {
				out = append(out, Memory{ID: ID(text), Text: text, Hook: scope})
			}
		}
	}
	return out, sc.Err()
}

func (s Store) Scopes() ([]string, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		switch {
		case e.IsDir() || !strings.HasSuffix(name, ".md"):
		case name == globalFile:
			out = append([]string{Global}, out...)
		default:
			out = append(out, strings.TrimSuffix(name, ".md"))
		}
	}
	return out, nil
}

type Words struct {
	Every string
	One   string
	Flag  string
}

var words = Words{Every: "every one", One: "one", Flag: "--for"}

func UseWords(w Words) { words = w }

func ScopeName(scope string) string {
	if scope == Global {
		return words.Every
	}
	return scope
}

func hookArg(scope string) string {
	if scope == Global {
		return ""
	}
	return " " + words.Flag + " " + scope
}

func (s Store) AddWithin(scope, text string, limit int) (Memory, error) {
	ms, err := s.List(scope)
	if err != nil {
		return Memory{}, err
	}
	size := len(text)
	for _, m := range ms {
		size += len(m.Text)
	}
	if size > limit {
		return Memory{}, fmt.Errorf("that would make %d characters of memories for %s, past memories.max-chars (%d): "+
			"compact them (`"+product.Command+" memory compact%s`) or remove some first",
			size, ScopeName(scope), limit, hookArg(scope))
	}
	return s.Add(scope, text)
}

func (s Store) Add(scope, text string) (Memory, error) {
	text = clean(text)
	if text == "" {
		return Memory{}, errors.New("a memory needs some text")
	}
	m := Memory{ID: ID(text), Text: text, Hook: scope}
	err := s.edit(scope, func(ms []Memory) ([]Memory, error) {
		for _, x := range ms {
			if x.ID == m.ID {
				return nil, fmt.Errorf("already remembered (%s)", x.ID)
			}
		}
		return append(ms, m), nil
	})
	return m, err
}

func (s Store) Remove(id string) (Memory, error) {
	return s.change(id, func(ms []Memory, i int) []Memory { return append(ms[:i], ms[i+1:]...) })
}

func (s Store) Edit(id, text string) (Memory, error) {
	text = clean(text)
	if text == "" {
		return Memory{}, errors.New("a memory needs some text; remove it instead")
	}
	m, err := s.change(id, func(ms []Memory, i int) []Memory {
		ms[i].Text, ms[i].ID = text, ID(text)
		return ms
	})
	m.Text, m.ID = text, ID(text)
	return m, err
}

func (s Store) Replace(scope string, texts []string) error {
	return s.edit(scope, func([]Memory) ([]Memory, error) {
		out := []Memory{}
		seen := map[string]bool{}
		for _, t := range texts {
			if t = clean(t); t != "" && !seen[ID(t)] {
				seen[ID(t)] = true
				out = append(out, Memory{ID: ID(t), Text: t, Hook: scope})
			}
		}
		return out, nil
	})
}

func (s Store) Forget(scope string) error {
	err := os.Remove(s.path(scope))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (s Store) change(id string, fn func(ms []Memory, i int) []Memory) (Memory, error) {
	scopes, err := s.Scopes()
	if err != nil {
		return Memory{}, err
	}
	for _, scope := range scopes {
		var found Memory
		err := s.edit(scope, func(ms []Memory) ([]Memory, error) {
			for i, m := range ms {
				if m.ID == id {
					found = m
					return fn(ms, i), nil
				}
			}
			return ms, nil
		})
		if err != nil {
			return Memory{}, err
		}
		if found.ID != "" {
			return found, nil
		}
	}
	return Memory{}, fmt.Errorf("no memory %q (see `"+product.Command+" memory list`)", id)
}

func (s Store) edit(scope string, fn func([]Memory) ([]Memory, error)) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	path := s.path(scope)
	return atomicfile.Locked(path, func() error { return s.rewrite(scope, path, fn) })
}

func (s Store) rewrite(scope, path string, fn func([]Memory) ([]Memory, error)) error {
	ms, err := s.List(scope)
	if err != nil {
		return err
	}
	header, err := header(path, scope)
	if err != nil {
		return err
	}
	ms, err = fn(ms)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString(header)
	for _, m := range ms {
		b.WriteString("- " + m.Text + "\n")
	}
	return atomicfile.Write(path, []byte(b.String()))
}

func header(path, scope string) (string, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		who := words.Every
		if scope != Global {
			who = "the " + scope + " " + words.One
		}
		return "# Memories for " + who + "\n\nOne per line starting with \"- \". Edit here or with `" + product.Command + " memory`.\n\n", nil
	}
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, line := range strings.SplitAfter(string(raw), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "- ") && line != "" {
			b.WriteString(line)
		}
	}
	return b.String(), nil
}

func (s Store) Render(hook string) (string, error) {
	global, err := s.List(Global)
	if err != nil {
		return "", err
	}
	own, err := s.List(hook)
	if err != nil {
		return "", err
	}
	all := slices.Concat(global, own)
	if len(all) == 0 {
		return "", nil
	}
	var b strings.Builder
	b.WriteString("Things I've asked you to remember:\n")
	for _, m := range all {
		b.WriteString("- " + m.Text + "\n")
	}
	return b.String(), nil
}
