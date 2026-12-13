package views

import (
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type saying func(t said.Text) string

var sayings = map[string]saying{}

func says(kind string, f saying) { sayings[kind] = f }

func fixed(kind, text string) { says(kind, func(said.Text) string { return text }) }

func format(kind, layout string) {
	says(kind, func(t said.Text) string {
		args := make([]any, 0, len(t.Args)+len(t.Of))
		for _, a := range t.Args {
			args = append(args, a)
		}
		for _, o := range t.Of {
			args = append(args, Say(o))
		}
		return fmt.Sprintf(layout, args...)
	})
}

func Say(t said.Text) string {
	if f, ok := sayings[t.Kind]; ok {
		return f(t)
	}
	return t.String()
}

func Fix(t said.Text) string {
	if t.IsZero() {
		return ""
	}
	return Say(t)
}

func SayAll(ts []said.Text) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = Say(t)
	}
	return out
}

type worded struct {
	err  error
	text string
}

func (w worded) Error() string { return w.text }
func (w worded) Unwrap() error { return w.err }

func Worded(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := err.(worded); ok {
		return err
	}
	text, changed := err.Error(), false
	for _, e := range chain(err) {
		if s, ok := e.(*said.Error); ok {
			if neutral := s.Error(); strings.Contains(text, neutral) {
				text, changed = strings.Replace(text, neutral, Say(s.Text), 1), true
			}
		}
	}
	if !changed {
		return err
	}
	return worded{err: err, text: text}
}

func chain(err error) []error {
	var out []error
	var walk func(error)
	walk = func(e error) {
		if e == nil {
			return
		}
		out = append(out, e)
		switch u := e.(type) {
		case interface{ Unwrap() []error }:
			for _, x := range u.Unwrap() {
				walk(x)
			}
		case interface{ Unwrap() error }:
			walk(u.Unwrap())
		}
	}
	walk(err)
	return out
}

func timeArg(t said.Text, i int) time.Time {
	at, _ := time.Parse(time.RFC3339, t.Arg(i))
	return at
}

func capitalized(s string) string { return words.Capitalize(s) }

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func init() {
	says("text", func(t said.Text) string { return t.Arg(0) })
	says("capitalized", func(t said.Text) string { return capitalized(Say(t.Inner(0))) })
	says("named", func(t said.Text) string { return Say(t.Inner(1)) + ": " + Say(t.Inner(0)) })
}
