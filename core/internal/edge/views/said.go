package views

import (
	"cmp"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/schedule"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

var storeNouns = map[string]string{edge.Tree: edge.Noun, edge.ClockNouns: edge.ClockNoun, edge.EventNouns: edge.EventNoun, "streams": "stream", "apps": "app", "plugins": "plugin", "datasets": "dataset", "remotes": "remote", "providers": "provider"}

func Noun(section string) string {
	if n, ok := storeNouns[section]; ok {
		return n
	}
	return cmp.Or(section, edge.Noun)
}

var fromFiles = map[string]string{"program": automations.ProgramFile, "stream": streams.File, "app": apps.File, "dataset": datasets.File}

func cmd(args ...string) string { return product.Command + " " + strings.Join(args, " ") }

func command(c said.Command) string {
	args := append([]string{Tree(c.Of)}, c.Args...)
	if c.For != "" {
		args = append(args, "--"+edge.ClockNoun, c.For)
	}
	if f, ok := fromFiles[c.From]; ok {
		args = append(args, "--from", "<folder>/"+f)
	}
	for i, arg := range args {
		if strings.Contains(arg, " ") {
			args[i] = `"` + arg + `"`
		}
	}
	return cmd(args...)
}

func Say(t said.Text) string {
	var b strings.Builder
	for _, p := range t.Parts {
		switch {
		case p.Noun != nil:
			b.WriteString(Noun(p.Noun.Section))
		case p.Command != nil:
			b.WriteString(command(*p.Command))
		case p.Schedule != "":
			b.WriteString(schedule.Text(p.Schedule))
		default:
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func Fix(t said.Text) string { return Say(t) }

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
	t := said.TextOf(err)
	if text := Say(t); text != err.Error() {
		return worded{err: err, text: text}
	}
	return err
}
