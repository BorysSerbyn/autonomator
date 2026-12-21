package notifier

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

const (
	Command    = "autono-notify"
	HealthURI  = "health://"
	NoticesURI = "notices://"
)

const watchEvery = 500 * time.Millisecond

type Listed struct {
	Notices []Notice `json:"notices"`
}

type Delivery struct {
	IDs []string `json:"ids" jsonschema:"the notices a display showed"`
}

type Choice struct {
	ID     string `json:"id"`
	Button string `json:"button,omitempty" jsonschema:"the label of the button chosen; none for a click on the notice itself"`
}

type Changes struct {
	Changed uint64 `json:"changed" jsonschema:"the marker of the newest change: list since it for what changes after"`
}

func Server(ctx context.Context, f *Folder) *sdk.Server {
	var watching sync.Once
	subscribed := &atomic.Bool{}
	var srv *sdk.Server
	srv = sdk.NewServer(&sdk.Implementation{Name: Command, Version: product.Version}, &sdk.ServerOptions{
		Instructions: "Keeps notices for displays to show, and what was done with them. It knows nothing of what a notice " +
			"is about: a click or a button opens its link, and whoever owns the link gives it its meaning.",
		SubscribeHandler: func(_ context.Context, req *sdk.SubscribeRequest) error {
			if req.Params.URI != NoticesURI {
				return fmt.Errorf("only %s can be subscribed to", NoticesURI)
			}
			subscribed.Store(true)
			watching.Do(func() { go watch(ctx, f, srv, subscribed) })
			return nil
		},
		UnsubscribeHandler: func(context.Context, *sdk.UnsubscribeRequest) error { return nil },
	})
	idempotent := &sdk.ToolAnnotations{IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)}
	sdk.AddTool(srv, &sdk.Tool{Name: "send", Annotations: idempotent, Description: "Send a notice: it's kept, and the displays " +
		"show it. Sending an ID it already has changes nothing and answers the notice it has."},
		func(_ context.Context, _ *sdk.CallToolRequest, m Message) (*sdk.CallToolResult, Notice, error) {
			sent, err := f.Send(m)
			return nil, sent, err
		})
	sdk.AddTool(srv, &sdk.Tool{Name: "list", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)},
		Description: "List notices, newest first (pending ones oldest first), each with when it was shown and what was chosen."},
		func(_ context.Context, _ *sdk.CallToolRequest, filter Filter) (*sdk.CallToolResult, Listed, error) {
			list, err := f.List(filter)
			return nil, Listed{Notices: nonNil(list)}, err
		})
	sdk.AddTool(srv, &sdk.Tool{Name: "delivered", Annotations: idempotent, Description: "Say that a display showed these notices."},
		func(_ context.Context, _ *sdk.CallToolRequest, d Delivery) (*sdk.CallToolResult, Listed, error) {
			list, err := f.Delivered(d.IDs)
			return nil, Listed{Notices: nonNil(list)}, err
		})
	sdk.AddTool(srv, &sdk.Tool{Name: "chose", Annotations: idempotent, Description: "Say that a notice was clicked, or one of " +
		"its buttons chosen. Only the first time is kept."},
		func(_ context.Context, _ *sdk.CallToolRequest, c Choice) (*sdk.CallToolResult, Notice, error) {
			n, err := f.Chose(c.ID, c.Button)
			return nil, n, err
		})
	srv.AddResource(&sdk.Resource{URI: HealthURI, Name: "health", MIMEType: "application/json",
		Description: "What's wrong with the notifier, worked out when read."},
		jsonResource(func() (any, error) { return f.Health(), nil }))
	srv.AddResource(&sdk.Resource{URI: NoticesURI, Name: "notices", MIMEType: "application/json",
		Description: "The marker of the newest change to the notices. A subscriber hears once as it subscribes, " +
			"then whenever anyone changes them: read the marker, and list since the last one read."},
		jsonResource(func() (any, error) {
			changed, err := f.Changed()
			return Changes{Changed: changed}, err
		}))
	return srv
}

func jsonResource(read func() (any, error)) sdk.ResourceHandler {
	return func(_ context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		v, err := read()
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(v)
		return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: req.Params.URI, MIMEType: "application/json", Text: string(raw)}}}, err
	}
}

func watch(ctx context.Context, f *Folder, srv *sdk.Server, subscribed *atomic.Bool) {
	var seen uint64
	tick := time.NewTicker(watchEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now, err := f.Changed()
		if err == nil && (subscribed.Swap(false) || now != seen) {
			seen = now
			_ = srv.ResourceUpdated(ctx, &sdk.ResourceUpdatedNotificationParams{URI: NoticesURI})
		}
	}
}

func nonNil(list []Notice) []Notice {
	if list == nil {
		return []Notice{}
	}
	return list
}
