//go:build unix

package engine

import (
	"os"
	"slices"
	"sync/atomic"
	"testing"
)

func TestAProviderIsUsedByWhatIsOnAndRunsOnIt(t *testing.T) {
	a := testApp(t)
	addApp(t, a, "mail", "true\n", "true\n", true)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\nneeds: [mail]\n", "exec sleep 1000\n")
	addProvider(t, a, "other", map[string]string{"url": "http://localhost:2/v1", "model": "small"})
	brief := writePrompt(t, a, "brief", "autonomator.on: {stream: cal}\nautonomator.outcome: {done: Done, nothingToDo: []}\n")
	setEnabled(t, a, "brief", true)
	startDaemon(t, a, "brief")
	c := asked(a)
	var watched atomic.Pointer[[]Provider]
	go c.WatchProviders(t.Context(), func(all AsOf[[]Provider], _ error) { watched.Store(&all.Is) })
	uses := func(when, provider string, is ...string) {
		t.Helper()
		usedBy := func(all []Provider) bool {
			return slices.ContainsFunc(all, func(p Provider) bool { return p.Name == provider && slices.Equal(p.UsedBy, is) })
		}
		eventually(t, when+", "+provider+" isn't listed as used by just what runs on it", func() bool { return usedBy(ok(c.Providers())(t)) })
		eventually(t, when+", "+provider+" isn't watched as used by just what runs on it", func() bool { return watched.Load() != nil && usedBy(*watched.Load()) })
	}
	uses("on", testProvider, "brief")
	uses("on", "other")

	setEnabled(t, a, "brief", false)
	uses("paused", testProvider)
	setEnabled(t, a, "brief", true)
	uses("resumed", testProvider, "brief")

	writeExe(t, a.Layout.in("apps", "mail"), "running", "exit 0\n")
	uses("the app behind its stream changed", testProvider)
	trusts(t, a, Apps, "mail")
	uses("the app behind its stream trusted again", testProvider, "brief")

	if _, err := c.SetSetting("automations.brief.llmProviders", "other, "+testProvider); err != nil {
		t.Fatal(err)
	}
	uses("listing another first", testProvider)
	uses("listing another first", "other", "brief")
	worked(t, c.EnableProvider("other", false))
	uses("the first one disabled", testProvider, "brief")
	uses("the first one disabled", "other")
	worked(t, c.EnableProvider("other", true))
	uses("the first one enabled again", "other", "brief")
	ok(c.Delete(Providers, "other"))(t)
	uses("the first one removed", testProvider, "brief")

	worked(t, os.Remove(brief.Path()))
	uses("deleted", testProvider)
}
