package engine

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const formerActuatorKey = "actuator:"

var formerActuators = map[string]string{
	"install updates":            (&appUpdate{}).Key(),
	"use the login shell's PATH": (&loginShell{}).Key(),
	"connect the MCP server":     (&mcpEndpoint{}).Key(),
}

const formerStateFilesKey = formerActuatorKey + "keep the state files in line"

func (g *graph) thingsOf(key string) []string {
	if key != formerStateFilesKey {
		return []string{thingOf(key)}
	}
	var out []string
	for key := range g.saveEach() {
		if !g.has(key) {
			key = g.dataFolder().Key()
		}
		if !slices.Contains(out, key) {
			out = append(out, key)
		}
	}
	return out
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
	sent, change, errs := a.sentNotices()
	for _, n := range sent.Kept() {
		switch {
		case !n.Red || !strings.HasPrefix(n.About, formerActuatorKey):
			continue
		case n.About == formerStateFilesKey:
			g, err := a.state()
			if err != nil {
				errs = append(errs, leftAsIs(fmt.Errorf("that its state files couldn't be written: %w", err)))
				continue
			}
			errs = append(errs, leftAsIs(g.alreadyTold(g.thingsOf(n.About))))
			n.Red = false
		default:
			n.About = thingOf(n.About)
		}
		errs = append(errs, leftAsIs(change(n)))
	}
	return errors.Join(errs...)
}

func (a *App) sentNotices() (sent archive.ReadOnly[reporters.Notice], change func(reporters.Notice) error, unread []error) {
	if a.graph != nil {
		tool := a.graph.notifyTool()
		return tool.notices(), func(n reporters.Notice) error {
			return a.graph.writer.apply(migrated(func(w state.Write) error { return tool.changes(w, n) }))
		}, nil
	}
	kept, err := archive.Open(a.Layout.Notices(), sentKept)
	return kept, kept.Change, []error{leftAsIs(err)}
}
