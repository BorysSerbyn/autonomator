package engine

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func memoriesOfEach(a *App, _ secrets.Store) error {
	if err := a.Layout.sees(Hooks); err != nil {
		return err
	}
	l := a.Layout
	dir := l.in("memories")
	files := glob(dir, "*.md")
	if len(files) > 0 && a.graph != nil {
		return leftAsIs(errWaitsForStart)
	}
	global := filepath.Join(dir, "_global.md")
	if i := slices.Index(files, global); i >= 0 {
		files = append(slices.Delete(files, i, i+1), global)
	}
	var left []error
	for _, path := range files {
		to := []string{strings.TrimSuffix(filepath.Base(path), ".md")}
		if path == global {
			to = l.promptNames()
		}
		err := l.moveMemories(path, to)
		if err != nil && !errors.As(err, new(leftItem)) {
			return err
		}
		left = append(left, err)
	}
	for _, lock := range glob(dir, "*.md.lock") {
		left = append(left, leftAsIs(removeIfThere(lock)))
	}
	_ = os.Remove(dir)
	return errors.Join(left...)
}

func (l Layout) promptNames() []string {
	var out []string
	for _, path := range glob(automations.Prompts(l.Automations()), "*"+prompts.Ext) {
		if name := strings.TrimSuffix(filepath.Base(path), prompts.Ext); names.Valid(name) {
			out = append(out, name)
		}
	}
	return out
}

func (l Layout) moveMemories(path string, to []string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return leftAsIs(err)
	}
	list, other := formerMemories(string(raw))
	switch {
	case len(list) == 0:
	case len(to) == 0:
		return leftAsIs(said.Errorf("%s has the memories every prompt had, and none is installed to get them: install one, or delete the file", path))
	case !names.Valid(to[0]):
		return leftAsIs(said.Errorf("%s: %q can't be an automation's name", path, to[0]))
	default:
		for _, name := range to {
			err := giveState(l, name, "memories", func(had memory.List) memory.List { return memory.Cleaned(slices.Concat(list, had)) })
			if err != nil {
				return err
			}
		}
	}
	if len(other) == 0 {
		return leftAsIs(removeIfThere(path))
	}
	if len(list) > 0 {
		if err := atomicfile.Write(path, []byte(strings.Join(other, "\n")+"\n")); err != nil {
			return err
		}
	}
	return leftAsIs(said.Errorf("%s has lines that aren't memories, which start with \"- \": add what you want remembered with `%s`, then delete the file",
		path, said.CmdFor("memory", "<name>", "add")))
}

func formerMemories(text string) (list memory.List, other []string) {
	var texts []string
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if memory, ok := strings.CutPrefix(line, "- "); ok {
			texts = append(texts, memory)
		} else if line != "" && !strings.HasPrefix(line, "# Memories for ") && !strings.HasPrefix(line, "One per line starting with ") {
			other = append(other, line)
		}
	}
	return memory.Cleaned(texts), other
}
