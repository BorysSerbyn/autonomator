package remote

import (
	"context"
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type (
	Message   = serve.Message[runstatus.Status, notifications.Notification]
	Client    = serve.Client[runstatus.Status, notifications.Notification]
	LinkState = serve.LinkState[runstatus.Status, notifications.Notification]
)

func Accept(otherApps bool) func(serve.Hello) error {
	return func(h serve.Hello) error {
		switch {
		case h.BundleID != product.BundleID() && !otherApps:
			return &serve.IncompatibleError{Theirs: &h, Reason: fmt.Sprintf("it runs %s %s, another app, and remotes.other-apps is off", h.App, h.Version)}
		case h.OS == "windows":
			return &serve.IncompatibleError{Theirs: &h, Reason: "it runs on Windows, which can't be a remote yet"}
		}
		return nil
	}
}

func Dial(ctx context.Context, t serve.Transport, otherApps bool) (*Client, error) {
	return serve.Dial[runstatus.Status, notifications.Notification](ctx, t, Accept(otherApps))
}

func NewLink(t serve.Transport, otherApps bool, onState func(LinkState), onMessage func(Message)) *serve.Link[runstatus.Status, notifications.Notification] {
	l := serve.NewLink(t, Accept(otherApps), onState, onMessage)
	l.Slept = sysenv.Slept
	return l
}

func Once(ctx context.Context, t serve.Transport, otherApps bool, command string, args map[string]any) (serve.Response, error) {
	res, err := Each(ctx, t, otherApps, command, []map[string]any{args})
	if len(res) == 0 {
		return serve.Response{}, err
	}
	return res[0], err
}

func Each(ctx context.Context, t serve.Transport, otherApps bool, command string, args []map[string]any) ([]serve.Response, error) {
	c, err := Dial(ctx, t, otherApps)
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	var out []serve.Response
	for _, a := range args {
		res, err := c.Do(ctx, command, a)
		if err != nil {
			return out, err
		}
		out = append(out, res)
		if res.Err() != nil {
			break
		}
	}
	return out, nil
}
