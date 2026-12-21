package notifier

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	TitleCap   = 500
	BodyCap    = 4 << 10
	MaxButtons = 3
	MaxTags    = 10
)

type Message struct {
	ID      string    `json:"id,omitempty" jsonschema:"optional: an ID of the sender's own; sending one the notifier already has changes nothing"`
	At      time.Time `json:"at,omitzero" jsonschema:"optional: when it happened, if not now; never in the future"`
	Title   string    `json:"title" jsonschema:"short, like a headline"`
	Body    string    `json:"body,omitempty" jsonschema:"a sentence or two"`
	Link    string    `json:"link,omitempty" jsonschema:"a URL clicking it opens"`
	Buttons []Button  `json:"buttons,omitempty" jsonschema:"at most 3, each a label and the URL choosing it opens"`
	Urgent  bool      `json:"urgent,omitempty" jsonschema:"only for what must be seen now: it breaks through focus modes"`
	Stays   bool      `json:"stays,omitempty" jsonschema:"true when it stays on screen, and is kept, until it's clicked or a button is chosen"`
	Tags    []string  `json:"tags,omitempty" jsonschema:"words of the sender's own, to find it by"`
}

type Notice struct {
	Message
	Delivered *time.Time `json:"delivered,omitempty" jsonschema:"when a display first showed it"`
	Clicked   *time.Time `json:"clicked,omitempty" jsonschema:"when it was first clicked"`
	Changed   uint64     `json:"changed" jsonschema:"the marker of its last change: list since it for what changed after"`
}

type Button struct {
	Label  string     `json:"label"`
	Link   string     `json:"link"`
	Chosen *time.Time `json:"chosen,omitempty" jsonschema:"when it was first chosen"`
}

func (n Notice) Answered() bool {
	return n.Clicked != nil || slices.ContainsFunc(n.Buttons, func(b Button) bool { return b.Chosen != nil })
}

func (n Notice) Pending() bool { return n.Delivered == nil && !n.Answered() }

func (n Notice) kept(oldest time.Time) bool { return !n.At.Before(oldest) || n.Stays && !n.Answered() }

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

func (m Message) prepared(now time.Time) (Notice, error) {
	n := Notice{Message: m}
	n.Title, n.Body = clip(strings.TrimSpace(n.Title), TitleCap), clip(strings.TrimSpace(n.Body), BodyCap)
	n.Tags = slices.DeleteFunc(slices.Clone(n.Tags), func(t string) bool { return strings.TrimSpace(t) == "" })
	n.Buttons = slices.Clone(n.Buttons)
	for i := range n.Buttons {
		n.Buttons[i].Label, n.Buttons[i].Chosen = strings.TrimSpace(n.Buttons[i].Label), nil
	}
	if n.At.IsZero() {
		n.At = now
	}
	return n, n.problem(now)
}

func (m Message) problem(now time.Time) error {
	var errs []error
	switch {
	case m.ID != "" && !idPattern.MatchString(m.ID):
		errs = append(errs, fmt.Errorf("an ID is letters, digits, dots, dashes and underscores, at most 100: %q", m.ID))
	case m.Title == "":
		errs = append(errs, errors.New("a notice needs a title"))
	case m.At.After(now):
		errs = append(errs, errors.New("a notice can't have happened in the future"))
	case len(m.Buttons) > MaxButtons:
		errs = append(errs, fmt.Errorf("a notice has at most %d buttons", MaxButtons))
	case len(m.Tags) > MaxTags:
		errs = append(errs, fmt.Errorf("a notice has at most %d tags", MaxTags))
	}
	if m.Link != "" {
		errs = append(errs, checkLink("its link", m.Link))
	}
	for i, b := range m.Buttons {
		if b.Label == "" {
			errs = append(errs, fmt.Errorf("button %d needs a label", i+1))
		} else if slices.ContainsFunc(m.Buttons[:i], func(o Button) bool { return o.Label == b.Label }) {
			errs = append(errs, fmt.Errorf("two buttons are labelled %q", b.Label))
		}
		errs = append(errs, checkLink(fmt.Sprintf("button %q's link", b.Label), b.Link))
	}
	return errors.Join(errs...)
}

func checkLink(what, link string) error {
	if u, err := url.Parse(link); err != nil || u.Scheme == "" || u.Opaque == "" && u.Host == "" && u.Path == "" {
		return fmt.Errorf("%s must be a URL: %q", what, link)
	}
	return nil
}

func clip(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit-1]) + "…"
}
