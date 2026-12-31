package engine

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

type OtherScriptsError struct{ App string }

func (e *OtherScriptsError) Error() string {
	return "the app " + e.App + " is here already, with other scripts than the ones that come with " + product.Command
}

func (o *CommandsOwn) TrustAppOf(ctx context.Context, known api.KnownAPI) error {
	name := known.Needs()
	is, err := o.AppView(name)
	if err != nil {
		if err := o.addsAppOf(ctx, known); err != nil {
			return err
		}
		if is, err = o.AppView(name); err != nil {
			return err
		}
	}
	if is.Trusted {
		return nil
	}
	for script, here := range map[string]*ScriptFacts{"running": is.RunningScript, "start": is.Start, "stop": is.Stop} {
		if here == nil || here.Checksum != programs.ChecksumText(known.Script(script)) {
			return &OtherScriptsError{name}
		}
	}
	reviewed, err := o.ReviewTrust(Apps, name)
	if err != nil {
		return err
	}
	_, err = o.ApplyTrust(Apps, name, reviewed, OnlyTrust)
	return err
}

func (o *CommandsOwn) addsAppOf(ctx context.Context, known api.KnownAPI) error {
	folder, err := os.MkdirTemp("", "app-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	if err := unpacked(known.App, folder); err != nil {
		return err
	}
	_, err = o.Add(ctx, Apps, known.Needs(), filepath.Join(folder, apps.File), false)
	return err
}

func unpacked(from fs.FS, folder string) error {
	return fs.WalkDir(from, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(from, path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(folder, path), b, 0o700)
	})
}

func (c *Client) AddKnownProvider(ctx context.Context, known api.KnownAPI) (name string, err error) {
	found, err := c.ProviderOffers(ctx)
	if err != nil {
		return "", err
	}
	offers := found.Each
	i := slices.IndexFunc(offers, func(o ProviderOffer) bool { return o.App == known.Needs() })
	if i < 0 {
		return "", fmt.Errorf("%s isn't offered any more", known.Title)
	}
	if there := offers[i].Added; len(there) > 0 && offers[i].Name != known.Connection {
		return there[0], nil
	}
	_, err = c.AddProvider(offers[i].Name, known.Fields(), false)
	return offers[i].Name, err
}
