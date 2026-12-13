package said

import (
	"errors"
	"strings"
)

type Text struct {
	Kind string   `json:"kind,omitempty"`
	Args []string `json:"args,omitempty"`
	Of   []Text   `json:"of,omitempty"`
}

func So(kind string, args ...string) Text { return Text{Kind: kind, Args: args} }

func Of(kind string, of ...Text) Text { return Text{Kind: kind, Of: of} }

func (t Text) With(of ...Text) Text {
	t.Of = append(append([]Text(nil), t.Of...), of...)
	return t
}

func (t Text) Inner(i int) Text {
	if i < len(t.Of) {
		return t.Of[i]
	}
	return Text{}
}

func (t Text) IsZero() bool { return t.Kind == "" }

func (t Text) Arg(i int) string {
	if i < len(t.Args) {
		return t.Args[i]
	}
	return ""
}

func (t Text) String() string {
	parts := append([]string{t.Kind}, t.Args...)
	for _, o := range t.Of {
		parts = append(parts, "("+o.String()+")")
	}
	return strings.Join(parts, " ")
}

type Error struct{ Text }

func Err(kind string, args ...string) error { return &Error{So(kind, args...)} }

func (e *Error) Error() string { return e.String() }

func As(err error) (Text, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e.Text, true
	}
	return Text{}, false
}

func FromErr(err error) (string, Text) {
	if err == nil {
		return "", Text{}
	}
	var found []Text
	var walk func(error)
	walk = func(e error) {
		switch u := e.(type) {
		case nil:
		case *Error:
			found = append(found, u.Text)
		case interface{ Unwrap() []error }:
			for _, x := range u.Unwrap() {
				walk(x)
			}
		case interface{ Unwrap() error }:
			walk(u.Unwrap())
		}
	}
	walk(err)
	if len(found) == 0 {
		return err.Error(), Text{}
	}
	return "", So("error", err.Error()).With(found...)
}

func Unsaid(ts []Text) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.String()
	}
	return out
}

func TextOf(err error) Text {
	text, worded := FromErr(err)
	if worded.IsZero() {
		return So("text", text)
	}
	return worded
}
