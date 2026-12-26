package engine

import (
	"fmt"
	"os"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func remotesAsFiles(a *App, _ secrets.Store) error {
	return a.Layout.outOfTheConfig("remotes", "remote", a.Layout.remoteAsAFile)
}

func (l Layout) remoteAsAFile(name, entry *yaml.Node) error {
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
