package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type configFile struct {
	leafOfTheApp
	tending
	ownFile
	content state.Value[configRead]
}

func (n *configFile) Implies() (says desired.Says) {
	if n.g.app.failureNotifications() {
		says = says.RightBelowTheApp(int(amongItsParts), notifyToolKey)
	}
	return says
}

func (n *configFile) toTakeIn() (string, bool) {
	there, looked := n.isOnDisk()
	return there, looked && n.differsFrom(there)
}

func (n *configFile) isOnDisk() (version string, looked bool) {
	is := n.g.dataFolder().onDisk()
	return is.config, is.things != nil
}

func takeConfig(_ context.Context, a *App, later tryAgain) (ownChange[*configFile], error) {
	writes := a.graph.config().written()
	there, _ := a.graph.config().toTakeIn()
	read, again := readConfig(a.Layout.Config())
	if again {
		later(readAgain)
	}
	return func(w state.Write, n *configFile) error {
		n.took(w, there, writes, again)
		return n.content.Holds(w, *read)
	}, nil
}

type configRead struct {
	values    settings.Values
	wrong     error
	unread    error
	misplaced []string
	former    []config.FormerSection
	problem   *problem.Problem
}

func (*configFile) Name() string { return configKey }
func (*configFile) Key() string  { return configKey }

func (g *graph) config() *configFile { return known(g, &configFile{}) }

func (n *configFile) problem() *problem.Problem { return n.read().problem }

type configOffer struct{ needsProvider bool }

func configJudged(is *configRead, taken *fileTaken, hooks hooksGo) statustree.Verdict {
	v := statustree.Verdict{NotTakenIn: taken == nil}
	if taken != nil && is != nil {
		v.Problems, v.Offers = is.problems(), &statustree.Offer{Of: configOffer{is.values.Bool(settings.NeedsProvider)}}
	}
	return hooks.shownIn(v)
}

func (is *configRead) problems() (out []problem.Problem) {
	if is.problem != nil {
		out = append(out, *is.problem)
	}
	for _, key := range is.misplaced {
		out = append(out, misplacedSetting(key))
	}
	for _, former := range is.former {
		out = append(out, problem.Problem{What: said.T("the config file has " + former.Key + ", which isn't read from there anymore: each is a file of its own now, " + former.Now),
			Fix: said.T("move it there, or take it out of the file"), Severity: problem.Attention, Quiet: true})
	}
	return out
}

func misplacedSetting(key string) problem.Problem {
	name, field, _ := automations.KeyOf(key)
	return problem.Problem{What: said.T("the config file sets " + key + ", which isn't read from there"),
		Fix: said.T("take it out of the file, and if you still want it: `", said.Cmd("settings", "set", automations.Key(name, field), "<value>"), "`"), Severity: problem.Attention, Quiet: true}
}

func readConfig(path string) (is *configRead, again bool) {
	raw, err := os.ReadFile(path)
	read := func(string) ([]byte, error) { return raw, err }
	now := &configRead{}
	former, unread := config.Former(path, read)
	now.former = former
	saved, wrong := (settings.Store{Path: path, Read: read}).Saved()
	values, bad := settings.ValuesOf(settings.Registry, saved)
	if bad != nil {
		bad = fmt.Errorf("config %s: %w", path, bad)
	}
	now.values, now.wrong, now.unread = values, cmp.Or(wrong, bad), wrong
	now.former = append(now.former, config.FormerSettings(saved)...)
	for _, key := range slices.Sorted(maps.Keys(saved)) {
		if _, _, own := automations.KeyOf(key); own {
			now.misplaced = append(now.misplaced, key)
		}
	}
	if why := cmp.Or(unread, now.wrong); why != nil {
		now.problem = &problem.Problem{What: said.T("the config file can't be read: " + why.Error()), Severity: problem.Error}
	}
	return now, err != nil && !errors.Is(err, fs.ErrNotExist)
}

func (n *configFile) read() *configRead {
	if n != nil {
		if c := n.content.Load(); c != nil {
			return c
		}
	}
	c := &configRead{}
	c.values, _ = settings.ValuesOf(settings.Registry, nil)
	return c
}

func (is *configRead) installedPages() ([]string, error) {
	return is.values.List(settings.InstalledPages), is.unread
}

const itsContent = "content"

func (g *graph) settings() evaluating.Input[settings.Values] {
	return evaluating.State(state.PartOf(configKey, itsContent), func() settings.Values { return g.config().read().values })
}

func (a *App) Settings() settings.Values { return a.graph.config().read().values }

func (a *App) settingsRead() (settings.Values, error) {
	c := a.graph.config().read()
	return c.values, c.wrong
}

const failureNotificationsSetting = "runs.failure-notifications"

func (a *App) failureNotifications() bool {
	return a.Settings().Bool(failureNotificationsSetting)
}
