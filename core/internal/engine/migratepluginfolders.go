package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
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

func pluginsInFolders(a *App, _ secrets.Store) error {
	moved := map[string]bool{}
	servers := a.Layout.outOfTheConfig("mcpServers", "plugin", func(name, entry *yaml.Node) error {
		to, err := formerServer(entry, filepath.Join(a.Layout.Plugins(), name.Value))
		if err == nil {
			err = a.pluginAsAFolder(name.Value, to)
		}
		moved[name.Value] = err == nil
		return err
	})
	accounts := a.Layout.outOfTheConfig("accounts", "account", func(name, entry *yaml.Node) error {
		of, to, err := formerAccount(entry)
		if err == nil {
			err = a.pluginAsAFolder(name.Value, to)
		}
		if err == nil && moved[of] && a.graph.ranServer(name.Value) {
			err = a.graph.trustsPlugin(of)
		}
		return err
	})
	return errors.Join(servers, accounts)
}

func (a *App) pluginAsAFolder(name string, to *yaml.Node) error {
	g, err := a.state()
	if err != nil {
		return err
	}
	if err := a.Layout.keepAsFolder(name, to); err != nil || !g.ranServer(name) {
		return err
	}
	return g.trustsPlugin(name)
}

func formerAccount(entry *yaml.Node) (of string, to *yaml.Node, err error) {
	var was struct {
		Of string `yaml:"of"`
	}
	if err := yamlfile.DecodeStrict(entry, &was); err != nil {
		return "", nil, err
	}
	if was.Of == "" {
		return "", nil, errors.New("of: names the plugin it's an account of")
	}
	to = &yaml.Node{Kind: yaml.MappingNode, HeadComment: entry.HeadComment}
	yamlfile.Set(to, "accountOf", &yaml.Node{Kind: yaml.ScalarNode, Value: was.Of})
	return was.Of, to, nil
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
		if folders, _ := Plugins.names(l); is.AccountOf != "" || !slices.Contains(folders, name) {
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

func (g *graph) ranServer(name string) bool {
	return slices.ContainsFunc(all[*automation](g), func(n *automation) bool {
		rec := n.trusted.Load()
		return rec != nil && rec.Surface != nil && slices.Contains(rec.Surface.Servers, name)
	})
}

func (g *graph) trustsPlugin(name string) error {
	x, err := Plugins.read(g.app.Layout, name)
	if err != nil {
		return nil
	}
	err = g.edit(Plugins.key(name), func(saved json.RawMessage) (json.RawMessage, error) {
		var v savedPlugin
		if len(saved) > 0 {
			if err := json.Unmarshal(saved, &v); err != nil {
				return nil, err
			}
		}
		v.Trust = &trust.Record{Approval: x.(*pluginDefinition).Approval, TrustedAt: time.Now()}
		return json.Marshal(v)
	})
	return errors.Join(err, g.save())
}
