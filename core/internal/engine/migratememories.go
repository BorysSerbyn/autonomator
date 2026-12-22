package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const formerGlobalMemories = "_global"

func memoriesOfEach(a *App, _ secrets.Store) error {
	l := a.Layout
	dir := l.in("memories")
	if !exists(dir) {
		return nil
	}
	if a.graph != nil {
		return leftAsIs(errWaitsForStart)
	}
	fileOf := func(name string) string { return filepath.Join(dir, name+".md") }
	given := map[string]memory.List{}
	for _, path := range glob(automations.Prompts(l.Automations()), "*"+prompts.Ext) {
		if name := strings.TrimSuffix(filepath.Base(path), prompts.Ext); names.Valid(name) {
			given[name] = nil
		}
	}
	shared, err := formerMemories(fileOf(formerGlobalMemories))
	if err != nil {
		return leftAsIs(err)
	}
	for name := range given {
		given[name] = shared
	}
	if len(given) == 0 && len(shared) > 0 {
		logf("no prompt is installed to give the memories every one had, so they go: %q", shared)
	}
	var left []error
	unread := map[string]bool{}
	for _, path := range glob(dir, "*.md") {
		name := strings.TrimSuffix(filepath.Base(path), ".md")
		if name == formerGlobalMemories {
			continue
		}
		own, err := formerMemories(path)
		if err == nil && !names.Valid(name) {
			err = fmt.Errorf("%s: %q can't be an automation's name", path, name)
		}
		if err != nil {
			unread[name] = true
			left = append(left, leftAsIs(err))
			continue
		}
		given[name] = memory.Cleaned(slices.Concat(given[name], own))
	}
	moved := []string{formerGlobalMemories}
	for name, list := range given {
		if len(list) == 0 {
			moved = append(moved, name)
			continue
		}
		err := giveState(l, name, "memories", func(had memory.List) memory.List { return memory.Cleaned(slices.Concat(list, had)) })
		if errors.As(err, new(leftItem)) {
			left = append(left, err)
			err = atomicfile.Write(fileOf(name), []byte("- "+strings.Join(list, "\n- ")+"\n"))
		} else {
			moved = append(moved, name)
		}
		if err != nil {
			return err
		}
	}
	for _, name := range moved {
		if unread[name] {
			continue
		}
		left = append(left, leftAsIs(removeIfThere(fileOf(name))), leftAsIs(removeIfThere(fileOf(name)+".lock")))
	}
	_ = os.Remove(dir)
	return errors.Join(left...)
}

func formerMemories(path string) (memory.List, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var texts []string
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimSpace(line)
		if text, ok := strings.CutPrefix(line, "- "); ok {
			texts = append(texts, text)
		} else if line != "" && !strings.HasPrefix(line, "# Memories for ") && !strings.HasPrefix(line, "One per line starting with ") {
			logf("%s has a line that isn't a memory, so it goes: %q", path, line)
		}
	}
	return memory.Cleaned(texts), nil
}
