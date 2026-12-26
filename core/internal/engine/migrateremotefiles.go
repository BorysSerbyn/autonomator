package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const formerRemotes = "remotes"

var (
	formerRemotesLine = regexp.MustCompile(`(?m)^["']?` + formerRemotes + `["']?[ \t]*:`)
	errNoneMoved      = errors.New("none of them moved")
)

func remotesAsFiles(a *App, _ secrets.Store) error {
	path := a.Layout.Config()
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var sections map[string]yaml.Node
	switch {
	case err != nil:
	case !formerRemotesLine.Match(raw):
		return nil
	default:
		err = yaml.Unmarshal(raw, &sections)
	}
	if err != nil {
		return leftAsIs(fmt.Errorf("the config's remotes: %w", err))
	}
	if _, there := sections[formerRemotes]; !there {
		return nil
	}
	var left error
	err = yamlfile.Edit(path, func(root *yaml.Node) error {
		if err := yamlfile.WithoutAliases(root); err != nil {
			return err
		}
		section := yamlfile.Get(root, formerRemotes)
		entries := slices.Clone(section.Content)
		if section.Kind != yaml.MappingNode && section.Tag != "!!null" {
			return errors.New("they aren't a mapping of names")
		}
		for i := 0; i+1 < len(entries); i += 2 {
			name, entry := entries[i], entries[i+1]
			if err := a.Layout.remoteAsAFile(name, entry); err != nil {
				left = errors.Join(left, leftAsIs(fmt.Errorf("the config's remote %s: %w", name.Value, err)))
				continue
			}
			yamlfile.Delete(section, name.Value)
		}
		switch len(section.Content) {
		case 0:
			yamlfile.Delete(root, formerRemotes)
		case len(entries):
			return errNoneMoved
		}
		return nil
	})
	if err != nil && !errors.Is(err, errNoneMoved) {
		left = errors.Join(left, leftAsIs(fmt.Errorf("the config's remotes: %w", err)))
	}
	return left
}

func (l Layout) remoteAsAFile(name, entry *yaml.Node) error {
	entry.HeadComment = name.HeadComment
	text, err := yaml.Marshal(entry)
	if err != nil {
		return err
	}
	path := remote.Path(l.Remotes(), name.Value)
	d, err := remote.Parse(name.Value, path, string(text))
	if err != nil {
		return err
	}
	if exists(path) {
		if is, err := remote.ReadIn(l.Remotes(), name.Value); err != nil || is.Address != d.Address {
			return fmt.Errorf("%s is already there, and says something else", l.called(path))
		}
		return nil
	}
	if err := os.MkdirAll(l.Remotes(), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(path, text)
}
