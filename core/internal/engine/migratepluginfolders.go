package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const (
	formerServers  = "mcpServers"
	formerAccounts = "accounts"
)

var formerPluginsLine = regexp.MustCompile(`(?m)^[ \t{]*["']?(?:` + formerServers + `|` + formerAccounts + `)["']?[ \t]*:`)

func pluginsInFolders(a *App, _ secrets.Store) error {
	raw, err := os.ReadFile(a.Layout.Config())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return leftAsIs(fmt.Errorf("the plugins in the config file: %w", err))
	}
	var has struct {
		Servers  *yaml.Node `yaml:"mcpServers"`
		Accounts *yaml.Node `yaml:"accounts"`
	}
	if err := yaml.Unmarshal(raw, &has); err != nil && !formerPluginsLine.Match(raw) || err == nil && has.Servers == nil && has.Accounts == nil {
		return nil
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("the plugins in the config file: %w", err))
	}
	var left []error
	err = yamlfile.Edit(a.Layout.Config(), func(root *yaml.Node) error {
		if err := yamlfile.WithoutAliases(root); err != nil {
			return err
		}
		servers, errs := a.Layout.moveOutPlugins(root, formerServers)
		accounts, more := a.Layout.moveOutPlugins(root, formerAccounts)
		left = append(errs, more...)
		if err := g.trustsWhatRan(append(servers, accounts...)); err != nil {
			return err
		}
		return g.save()
	})
	if err != nil {
		left = append(left, leftAsIs(fmt.Errorf("the plugins in the config file: %w", err)))
	}
	return errors.Join(append(left, g.settle(context.Background()))...)
}

func (l Layout) moveOutPlugins(root *yaml.Node, section string) (moved []string, left []error) {
	entries := yamlfile.Get(root, section)
	switch {
	case entries == nil:
		return nil, nil
	case entries.Kind == yaml.ScalarNode && entries.Tag == "!!null":
		yamlfile.Delete(root, section)
		return nil, nil
	case entries.Kind != yaml.MappingNode:
		return nil, []error{leftAsIs(fmt.Errorf("the config file's %s isn't a list of plugins by name", section))}
	}
	for i := 0; i+1 < len(entries.Content); i += 2 {
		name := entries.Content[i].Value
		if err := l.moveOutPlugin(section, entries.Content[i], entries.Content[i+1]); err != nil {
			left = append(left, leftAsIs(fmt.Errorf("the config file's %s.%s: %w", section, name, err)))
			continue
		}
		moved = append(moved, name)
	}
	for _, name := range moved {
		yamlfile.Delete(entries, name)
	}
	if len(entries.Content) == 0 {
		yamlfile.Delete(root, section)
	}
	return moved, left
}

func (l Layout) moveOutPlugin(section string, key, entry *yaml.Node) error {
	folder := filepath.Join(l.Plugins(), key.Value)
	convert := formerServer
	if section == formerAccounts {
		convert = formerAccount
	}
	to, err := convert(entry, folder)
	if err != nil {
		return err
	}
	to.HeadComment = strings.TrimSpace(key.HeadComment + "\n" + to.HeadComment)
	return l.keepAsFolder(key.Value, to)
}

func formerAccount(entry *yaml.Node, _ string) (*yaml.Node, error) {
	var was struct {
		Of string `yaml:"of"`
	}
	if err := yamlfile.DecodeStrict(entry, &was); err != nil {
		return nil, err
	}
	if was.Of == "" {
		return nil, errors.New("of: names the plugin it's an account of")
	}
	to := &yaml.Node{Kind: yaml.MappingNode}
	yamlfile.Set(to, "accountOf", &yaml.Node{Kind: yaml.ScalarNode, Value: was.Of})
	return to, nil
}

func formerServer(entry *yaml.Node, folder string) (*yaml.Node, error) {
	var was struct {
		Description    string `yaml:"description,omitempty"`
		mcp.ServerSpec `yaml:",inline"`
		Permissions    []string `yaml:"permissions,omitempty"`
	}
	if err := yamlfile.DecodeStrict(entry, &was); err != nil {
		return nil, err
	}
	to := *entry
	if to.Style = 0; yamlfile.Get(entry, "<<") != nil {
		if err := to.Encode(was); err != nil {
			return nil, err
		}
	}
	if was.Command == "" {
		return &to, nil
	}
	dir, err := filepath.Abs(was.Dir)
	if err != nil {
		return nil, err
	}
	command := was.Command
	if strings.ContainsAny(command, "/"+string(filepath.Separator)) && !filepath.IsAbs(command) {
		command = filepath.Join(dir, command)
	}
	if rel, inside := strings.CutPrefix(filepath.Clean(command), folder+string(filepath.Separator)); inside {
		command = "./" + filepath.ToSlash(rel)
	}
	yamlfile.Set(&to, "command", &yaml.Node{Kind: yaml.ScalarNode, Value: command})
	if dir == folder {
		yamlfile.Delete(&to, "dir")
	} else {
		yamlfile.Set(&to, "dir", &yaml.Node{Kind: yaml.ScalarNode, Value: dir})
	}
	return &to, nil
}

func (l Layout) keepAsFolder(name string, to *yaml.Node) error {
	path := Plugins.file(l, name)
	was, unread := os.ReadFile(path)
	if unread != nil && !errors.Is(unread, fs.ErrNotExist) {
		return unread
	}
	if before, err := plugins.Parse(name, path, string(was)); err == nil && yamlfile.Get(to, "description") == nil && before.Description() != "" {
		yamlfile.Set(to, "description", &yaml.Node{Kind: yaml.ScalarNode, Value: before.Description()})
	}
	source, err := yaml.Marshal(to)
	if err != nil {
		return err
	}
	is, err := plugins.Parse(name, path, string(source))
	if err != nil {
		return err
	}
	if unread == nil {
		there, notLoading := plugins.ReadIn(l.Plugins(), name)
		if placed, err := plugins.Placed(l.Plugins(), is, filepath.Dir(path)); err == nil && notLoading == nil && saysTheSame(there, placed) {
			return nil
		}
		if is.AccountOf != "" {
			return said.Errorf("%s is another plugin's: rename one of the two", path)
		}
		if err := keepBeside(path, was); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(path, source)
}

func saysTheSame(x, y plugins.Definition) bool {
	return x.Description() == y.Description() && x.AccountOf == y.AccountOf && reflect.DeepEqual(x.Spec, y.Spec) && reflect.DeepEqual(x.Permissions, y.Permissions)
}

func keepBeside(path string, was []byte) error {
	for i := 1; ; i++ {
		kept := path + ".former"
		if i > 1 {
			kept += fmt.Sprintf("-%d", i)
		}
		f, err := os.OpenFile(kept, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, err = f.Write(was)
		return errors.Join(err, f.Close())
	}
}

func (g *graph) trustsWhatRan(moved []string) error {
	ran := map[string]bool{}
	for _, n := range all[*automation](g) {
		if rec := n.trusted.Load(); rec != nil && rec.Surface != nil {
			for _, server := range rec.Surface.Servers {
				ran[server] = true
			}
		}
	}
	trusts := func(name string) (accountOf string, err error) {
		x, err := Plugins.read(g.app.Layout, name)
		if err != nil {
			return "", nil
		}
		is := x.(*pluginDefinition)
		return is.AccountOf, g.edit(Plugins.key(name), func(saved json.RawMessage) (json.RawMessage, error) {
			var v savedPlugin
			if len(saved) > 0 {
				if err := json.Unmarshal(saved, &v); err != nil {
					return nil, err
				}
			}
			v.Trust = &trust.Record{Approval: is.Approval, TrustedAt: time.Now()}
			return json.Marshal(v)
		})
	}
	for _, name := range moved {
		if !ran[name] {
			continue
		}
		of, err := trusts(name)
		if err == nil && slices.Contains(moved, of) {
			_, err = trusts(of)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
