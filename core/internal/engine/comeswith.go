package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

type comesWithTheApp struct {
	templates []templates.Template
	unread    error
}

func (is *comesWithTheApp) app(name string) *templates.Template {
	i := slices.IndexFunc(is.templates, func(t templates.Template) bool { return t.Form.(Store) == Apps && t.Name == name })
	if i < 0 {
		return nil
	}
	return &is.templates[i]
}
