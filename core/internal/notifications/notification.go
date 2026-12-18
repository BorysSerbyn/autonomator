package notifications

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	SourceSystem = "system"
	SourceRun    = "run"
)

type Notification struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Source string    `json:"source" jsonschema:"enum=system,enum=run" desc:"Source is \"system\" (the app's own: something that turned red or recovered, a catch-up's end,\nan app not reopened, an update) or \"run\" (what was asked for in a run:\na plugin's, such as notify_me's, or a program's through $PA_NOTIFY)."`
	Title  string    `json:"title"`
	Body   string    `json:"body,omitempty"`
	runstatus.Target
	Urgent         bool       `json:"urgent,omitempty" desc:"Urgent breaks through focus modes where the OS allows (macOS\ntime-sensitive, Linux critical urgency)."`
	DeliveredAt    *time.Time `json:"deliveredAt,omitempty" desc:"DeliveredAt is when a frontend showed it; absent until then."`
	Acknowledge    bool       "json:\"acknowledge,omitempty\" desc:\"Acknowledge is true when it waits for me to acknowledge it (only source\\nrun may): frontends show it with an Acknowledge action that runs\\n`notifications ack <id>`, and health is attention (unless something\\nmakes it error) until then.\""
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty" desc:"AcknowledgedAt is when I acknowledged it; absent while it waits."`
}

func New(n Notification, now time.Time) Notification {
	n.ID, n.At = idAt(now), now
	n.DeliveredAt, n.AcknowledgedAt = nil, nil
	if n.Source != SourceRun {
		n.URL, n.Acknowledge = "", false
	}
	if n.Action == "" {
		n.Target = n.Aimed("show-app")
	}
	return n
}

func idAt(now time.Time) string {
	random := make([]byte, 8)
	_, _ = rand.Read(random)
	return now.UTC().Format("20060102T150405") + "-" + hex.EncodeToString(random)
}

func Valid(title, body, link string, acknowledge bool) error {
	switch {
	case strings.TrimSpace(title) == "":
		return errors.New("a notification needs a title")
	case acknowledge && strings.TrimSpace(body) == "":
		return errors.New("a body is required for a notification to acknowledge: what I'm to act on")
	case link != "":
		return checkLink(link)
	}
	return nil
}

func checkLink(link string) error {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("a notification's link must be an http or https URL with a host: " + link)
	}
	return nil
}

func (n Notification) Waiting() bool { return n.Acknowledge && n.AcknowledgedAt == nil }

func (n Notification) Readable() Notification {
	if n.Source != SourceRun {
		n.Source = SourceSystem
	}
	if n.URL != "" && checkLink(n.URL) != nil {
		n.URL = ""
	}
	if n.Hook == "" {
		n.Run, n.Gaps, n.Review = "", false, false
	}
	if !n.aimedWell() {
		n.Target = n.Aimed("show-app")
	}
	return n
}

func (n Notification) aimedWell() bool {
	switch n.Action {
	case "open-url":
		return n.URL != ""
	case "show-run":
		return n.Hook != ""
	case "show-stream":
		return n.Stream != ""
	case "show-updates", "show-setup", "show-notifications", "show-remotes", "show-app":
		return true
	}
	return false
}

func (n *Notification) Qualify(of func(*string)) {
	for _, name := range []*string{&n.ID, &n.Hook, &n.Run, &n.Stream} {
		of(name)
	}
}

const systemBodyCap = 240

func SystemBody(s string) string {
	runes := []rune(s)
	if len(runes) <= systemBodyCap {
		return s
	}
	return string(runes[:systemBodyCap-1]) + "…"
}
