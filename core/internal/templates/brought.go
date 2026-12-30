package templates

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

func (t Template) Brought(all []Template, installed func(form Form, name string) bool) ([]Template, error) {
	return (&walk{all: all, installed: installed}).from(t)
}

func (t Template) broughtAnywhere(all []Template) ([]Template, error) {
	return (&walk{all: all, anywhere: true}).from(t)
}

type walk struct {
	all       []Template
	installed func(form Form, name string) bool
	anywhere  bool
	out       []Template
	wrong     []error
}

func (w *walk) from(t Template) ([]Template, error) {
	w.below(t, []string{t.ID})
	return w.out, errors.Join(w.wrong...)
}

func (w *walk) below(t Template, from []string) {
	for _, b := range t.brings {
		if w.installed != nil && w.installed(b.form, b.name) {
			continue
		}
		kind := b.form.Noun()
		are := slices.DeleteFunc(slices.Clone(w.all), func(a Template) bool { return a.Form != b.form || a.Name != b.name })
		if len(are) != 1 {
			if len(are) > 1 {
				w.wrong = append(w.wrong, fmt.Errorf("%s needs the %s %s, and %d templates are that %s", t.ID, kind, b.name, len(are), kind))
			} else if b.form.Required() {
				w.wrong = append(w.wrong, fmt.Errorf("%s needs the %s %s, and no template is that %s", t.ID, kind, b.name, kind))
			}
			continue
		}
		is := are[0]
		switch {
		case !w.anywhere && !b.form.Required() && !is.RunsHere():
			continue
		case slices.Contains(from, is.ID):
			w.wrong = append(w.wrong, fmt.Errorf("%s need each other, so none could be installed first", strings.Join(from[slices.Index(from, is.ID):], ", ")))
		case t.On != "" && len(is.Events) > 0 && !slices.Contains(is.Events, t.On):
			w.wrong = append(w.wrong, fmt.Errorf("%s listens for %s, which the %s %s (%s) doesn't declare (%s)", t.ID, t.On, kind, is.Name, is.ID, strings.Join(is.Events, ", ")))
		case !slices.ContainsFunc(w.out, func(o Template) bool { return o.ID == is.ID }):
			w.below(is, append(slices.Clone(from), is.ID))
			w.out = append(w.out, is)
		}
	}
}
