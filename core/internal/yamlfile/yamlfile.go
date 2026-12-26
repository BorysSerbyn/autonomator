package yamlfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"go.yaml.in/yaml/v3"
)

func EditSection(path, key string, fn func(section *yaml.Node) error) error {
	return Edit(path, func(root *yaml.Node) error {
		section := Get(root, key)
		if section == nil || section.Kind != yaml.MappingNode {
			section = &yaml.Node{Kind: yaml.MappingNode}
			Set(root, key, section)
		}
		return fn(section)
	})
}

func Edit(path string, fn func(root *yaml.Node) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicfile.Locked(path, func() error {
		raw, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		out, err := Edited(raw, fn)
		if err != nil {
			return fmt.Errorf("config %s: %w", path, err)
		}
		return atomicfile.Write(path, out)
	})
}

func Edited(raw []byte, fn func(root *yaml.Node) error) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("top level must be a mapping")
	}
	if err := fn(root); err != nil {
		return nil, err
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(out, new(any)); err != nil {
		return nil, fmt.Errorf("left as it is, as the edit would break it: %w", err)
	}
	return out, nil
}

func WithoutAliases(root *yaml.Node) error {
	if err := root.Decode(new(any)); err != nil {
		return err
	}
	inPlace(root)
	return nil
}

func inPlace(n *yaml.Node) {
	if n.Kind == yaml.AliasNode {
		*n = *copied(n.Alias)
	}
	n.Anchor = ""
	for _, c := range n.Content {
		inPlace(c)
	}
}

func copied(n *yaml.Node) *yaml.Node {
	c := *n
	c.Content = make([]*yaml.Node, len(n.Content))
	for i := range n.Content {
		c.Content[i] = copied(n.Content[i])
	}
	return &c
}

func Get(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func Set(m *yaml.Node, key string, val *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = val
			return
		}
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, val)
}

func Delete(m *yaml.Node, key string) bool {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return true
		}
	}
	return false
}
