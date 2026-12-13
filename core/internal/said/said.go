package said

import (
	"fmt"
	"strings"
)

type Text struct {
	Parts []Part `json:"parts,omitempty"`
}

type Part struct {
	Text     string   `json:"text,omitempty"`
	Noun     *Noun    `json:"noun,omitempty"`
	Command  *Command `json:"command,omitempty"`
	Schedule string   `json:"schedule,omitempty"`
}

type Noun struct {
	Section string `json:"section,omitempty"`
}

type Command struct {
	Of   string   `json:"of"`
	Args []string `json:"args,omitempty"`
	From string   `json:"from,omitempty"`
	For  string   `json:"for,omitempty"`
}

func ScheduleOf(cron string) Part { return Part{Schedule: cron} }

func NounOf(section string) Part { return Part{Noun: &Noun{Section: section}} }

func Cmd(of string, args ...string) Part { return Part{Command: &Command{Of: of, Args: args}} }

func CmdFor(of, name string, args ...string) Part {
	return Part{Command: &Command{Of: of, Args: args, For: name}}
}

func CmdFrom(of, from string, args ...string) Part {
	return Part{Command: &Command{Of: of, Args: args, From: from}}
}

func T(pieces ...any) Text {
	var t Text
	for _, p := range pieces {
		t = t.add(p)
	}
	return t
}

func (t Text) add(p any) Text {
	switch v := p.(type) {
	case Text:
		for _, q := range v.Parts {
			t = t.add(q)
		}
	case Part:
		if last := len(t.Parts) - 1; v.Text != "" && last >= 0 && t.Parts[last].Text != "" {
			t.Parts[last].Text += v.Text
		} else if v != (Part{}) {
			t.Parts = append(t.Parts, v)
		}
	case string:
		t = t.add(Part{Text: v})
	case error:
		t = t.add(TextOf(v))
	default:
		t = t.add(Part{Text: fmt.Sprint(v)})
	}
	return t
}

func F(format string, args ...any) Text {
	var t Text
	for {
		i := strings.IndexByte(format, '%')
		if i < 0 || i == len(format)-1 {
			return t.add(format)
		}
		t = t.add(format[:i])
		end := i + 1 + strings.IndexFunc(format[i+1:], func(r rune) bool { return r == '%' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' })
		if end < i+1 {
			return t.add(format[i:])
		}
		verb := format[i : end+1]
		format = format[end+1:]
		if verb == "%%" {
			t = t.add("%")
			continue
		}
		var arg any
		if len(args) > 0 {
			arg, args = args[0], args[1:]
		}
		switch v := arg.(type) {
		case Text, Part, error:
			t = t.add(v)
		default:
			t = t.add(fmt.Sprintf(verb, v))
		}
	}
}

func Join(sep string, ts ...Text) Text {
	var t Text
	for i, x := range ts {
		if i > 0 {
			t = t.add(sep)
		}
		t = t.add(x)
	}
	return t
}

func (t Text) IsZero() bool { return len(t.Parts) == 0 }

var words func(Text) string

func UseWords(say func(Text) string) { words = say }

func (t Text) String() string {
	if words != nil {
		return words(t)
	}
	var b strings.Builder
	for _, p := range t.Parts {
		switch {
		case p.Noun != nil:
			b.WriteString("{" + p.Noun.Section + "}")
		case p.Command != nil:
			b.WriteString("{" + strings.Join(append([]string{p.Command.Of}, p.Command.Args...), " ") + "}")
		case p.Schedule != "":
			b.WriteString("{" + p.Schedule + "}")
		default:
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

type Error struct{ Text }

func (e *Error) Error() string { return e.String() }

func Errorf(format string, args ...any) error { return &Error{F(format, args...)} }

func TextOf(err error) Text {
	if err == nil {
		return Text{}
	}
	text := err.Error()
	var out Text
	var walk func(error)
	walk = func(e error) {
		switch u := e.(type) {
		case nil:
		case *Error:
			if i := strings.Index(text, u.Error()); i >= 0 {
				out = out.add(text[:i]).add(u.Text)
				text = text[i+len(u.Error()):]
			}
		case interface{ Unwrap() []error }:
			for _, x := range u.Unwrap() {
				walk(x)
			}
		case interface{ Unwrap() error }:
			walk(u.Unwrap())
		}
	}
	walk(err)
	return out.add(text)
}

func FromErr(err error) (string, Text) {
	if err == nil {
		return "", Text{}
	}
	return TextOf(err).String(), Text{}
}

func Settle(text *string, t *Text) {
	if !t.IsZero() {
		*text = t.String()
	}
	*t = Text{}
}
