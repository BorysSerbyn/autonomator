package engine

import (
	"errors"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const formerActuatorKey = "actuator:"

var formerActuators = map[string]string{
	"install updates":              (&appUpdate{}).Key(),
	"use the login shell's PATH":   (&loginShell{}).Key(),
	"connect the MCP server":       (&mcpEndpoint{}).Key(),
	"keep the state files in line": (&dataFolder{}).Key(),
}

func thingOf(key string) string {
	name, was := strings.CutPrefix(key, formerActuatorKey)
	if !was {
		return key
	}
	if thing, ok := formerActuators[name]; ok {
		return thing
	}
	if app, ok := between(name, "keep ", " open"); ok {
		return newExternalApp(app).Key()
	}
	if id, ok := between(name, "ask for the ", " permission"); ok {
		return (&Permission{id: id}).Key()
	}
	return key
}

func between(s, before, after string) (string, bool) {
	s, starts := strings.CutPrefix(s, before)
	s, ends := strings.CutSuffix(s, after)
	return s, starts && ends
}

func redsOnTheirThings(a *App, _ secrets.Store) error {
	if !exists(a.Layout.Notices()) {
		return nil
	}
	sent, err := archive.Open(a.Layout.Notices(), sentKept)
	if a.graph != nil {
		sent, err = a.graph.notifyTool().notices(), nil
	}
	errs := []error{leftAsIs(err)}
	for _, n := range sent.Kept() {
		if thing := thingOf(n.About); n.Red && thing != n.About {
			n.About = thing
			errs = append(errs, leftAsIs(sent.Change(n)))
		}
	}
	return errors.Join(errs...)
}
