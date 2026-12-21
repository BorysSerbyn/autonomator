package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

const (
	NotifyTool              = "notify_me"
	notificationsPermission = "notifications"
)

type notice struct {
	Title       string `json:"title" jsonschema:"short, like a headline"`
	Body        string `json:"body,omitempty" jsonschema:"a sentence or two; required with acknowledge, where it may be long (a whole report): the banner shows its start, the app's Notifications screen its first lines (its row copies all of it)"`
	URL         string `json:"url,omitempty" jsonschema:"a link (http or https) it's about, such as a pull request: clicking the notification opens it"`
	Urgent      bool   `json:"urgent,omitempty" jsonschema:"only for something I must see now: it breaks through focus modes"`
	Acknowledge bool   `json:"acknowledge,omitempty" jsonschema:"true when I must act on it, e.g. someone asked me for something: it waits, with an Acknowledge button, and the app's status asks for my attention until I acknowledge it"`
}

func noticeIn(raw []byte) (notice, error) {
	var n notice
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&n); err != nil {
		return n, err
	}
	return n, notifications.Valid(n.Title, n.Body, n.URL, n.Acknowledge)
}

func (n notice) told() Changes {
	return Changes{Notifications: []Notification{{Notification: notifications.Notification{
		Source: notifications.SourceRun, Title: words.Clip(n.Title, words.LineCap), Body: words.Clip(n.Body, words.BodyCap), Urgent: n.Urgent, Acknowledge: n.Acknowledge,
		Target: runstatus.Target{URL: n.URL}}}}}
}

var noticeSchema = func() map[string]any {
	s, err := jsonschema.For[notice](nil)
	if err != nil {
		panic(err)
	}
	m, _ := llm.ToMap(s)
	return m
}()

func appTools(submit func(Changes) error) []llm.Tool {
	return []llm.Tool{{
		Name: NotifyTool,
		Description: "Notify me with a desktop notification. Keep it brief; use it for what needs my attention, " +
			"not for progress reports. Give url when it's about something with a link (a pull request, a thread): " +
			"clicking the notification opens it; without one, clicking opens this run's details. " +
			"Set acknowledge for what I must act on and mustn't miss (one notification per thing, e.g. each request " +
			"someone made of me): it waits for me to acknowledge it, and the app's status asks for my attention until I do; " +
			"plain notifications are for what's only worth knowing.",
		InputSchema: noticeSchema,
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
		Call: func(_ context.Context, args map[string]any) (*sdk.CallToolResult, error) {
			raw, _ := json.Marshal(args)
			n, err := noticeIn(raw)
			if err == nil {
				err = submit(n.told())
			}
			text := "Shown; clicking it opens the run."
			switch {
			case err != nil:
				text = err.Error()
			case n.Acknowledge:
				text = "Shown; it waits for me to acknowledge it."
			case n.URL != "":
				text = "Shown; clicking it opens the link."
			}
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}, IsError: err != nil}, nil
		},
	}}
}

func (h *host) Notify(n pluginapi.Notice) (string, error) {
	run := h.run.Run
	note, err := h.a.addRunNotification(run.Hook, h.a.SectionOf(run.Hook), run.ID, n, time.Now)
	return note.ID, err
}

func (a *App) addRunNotification(name, section, runID string, n pluginapi.Notice, clock func() time.Time) (notifications.Notification, error) {
	if err := notifications.Valid(n.Title, n.Body, n.URL, n.Acknowledge); err != nil {
		return notifications.Notification{}, err
	}
	return a.notify(notifications.Notification{
		Source: notifications.SourceRun, Title: words.Clip(n.Title, words.LineCap), Body: words.Clip(n.Body, words.BodyCap), Urgent: n.Urgent, Acknowledge: n.Acknowledge,
		Target: runstatus.Target{URL: n.URL, Hook: name, Section: section, Run: runID},
	}, clock())
}
