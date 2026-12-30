//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type chain struct {
	t   *testing.T
	cfg string
}

func newChain(t *testing.T) chain {
	cfg := enginetest.Fixture(t, nil, nil).Layout.Config()
	enginetest.Daemon(t, cfg)
	return chain{t, cfg}
}

func TestAReviewShowsEachThingOnceAndOnlyWhatTheYesWontSettle(t *testing.T) {
	c := newChain(t)
	mustCLI(t, c.cfg, "datasets", "add", "days", "--from", datasetFiles(t, daysDataset))
	uses := func(name, reliesOn string) {
		desc := "executable: ./prog\nwrites: true\nschedule: \"0 9 1 1 *\"\ndatasets: [days]\n" + reliesOn
		cliJSON[Change](t, c.cfg, "automations", "create", name, "--from", programSource(t, desc, "true\n"))
	}
	uses("collector", "")
	uses("analysis", "relies-on: [collector]\n")
	uses("report", "relies-on: [analysis]\n")
	reviewed := func() (trusts, unmet []string) {
		r := cliJSON[views.HookView](t, c.cfg, "automations", "trust", "report", "--check").Review
		for _, row := range r.Trusts {
			trusts = append(trusts, row.Title)
		}
		for _, p := range r.Unmet {
			unmet = append(unmet, p.Text)
		}
		return trusts, unmet
	}
	trusts, unmet := reviewed()
	if !slices.Equal(trusts, []string{"The dataset days", "The automation analysis", "The automation collector"}) ||
		!slices.Equal(unmet, []string{"analysis is paused", "collector is paused"}) {
		t.Errorf("it trusts %q, and leaves %q", trusts, unmet)
	}
	mustCLI(t, c.cfg, "automations", "resume", "analysis")
	if _, unmet = reviewed(); !slices.Equal(unmet, []string{"collector is paused"}) {
		t.Errorf("with analysis on, it leaves %q", unmet)
	}
	mustCLI(t, c.cfg, "automations", "trust", "report", "--yes", "--resume")
	if trusts, unmet = reviewed(); len(trusts) != 0 || !slices.Equal(unmet, []string{"collector is paused"}) {
		t.Errorf("once it's trusted, it trusts %q, and leaves %q", trusts, unmet)
	}
}

func TestOneYesTurnsOnAllThatsBelowWhenIAskForIt(t *testing.T) {
	c := newChain(t)
	c.adds("collector", "true\n")
	c.adds("analysis", "true\n", "collector")
	c.adds("report", "echo reported\n", "analysis")
	offered := func(label string) {
		t.Helper()
		i := slices.IndexFunc(c.says("report").Actions, func(a views.Action) bool { return a.Name == "turn-on-all" })
		if label == "" && i < 0 {
			return
		}
		if i < 0 || c.says("report").Actions[i].Confirm.Title != label {
			t.Fatalf("it offers %+v, not %q", c.says("report").Actions, label)
		}
	}
	offered("Trust and Turn On All")
	mustCLI(t, c.cfg, "automations", "trust", "report", "--yes")
	offered("Turn On All")
	if out := mustCLI(t, c.cfg, "automations", "trust", "report", "--yes", "--resume-all"); !strings.Contains(out, "Turned on analysis, collector too") {
		t.Fatalf("it says %q", out)
	}
	for _, name := range []string{"collector", "analysis", "report"} {
		c.wants(name, runstatus.HealthOK, "")
		if is := c.says(name); !is.Enabled || !is.Trusted {
			t.Fatalf("%s isn't on: %+v", name, is)
		}
	}
	offered("")
	mustCLI(t, c.cfg, "automations", "pause", "collector")
	c.adds("summary", "true\n", "report")
	if out := mustCLI(t, c.cfg, "automations", "trust", "summary", "--yes", "--resume-all"); strings.Contains(out, "is paused") {
		t.Fatalf("it says that what it turns on is paused:\n%s", out)
	}
	mustCLI(t, c.cfg, "automations", "pause", "collector")
	mustCLI(t, c.cfg, "automations", "trust", "report", "--yes", "--resume-all")
	mustCLI(t, c.cfg, "run", "report")
}

func (c chain) adds(name, body string, reliesOn ...string) {
	c.t.Helper()
	desc := "executable: ./prog\nwrites: false\nschedule: \"0 9 1 1 *\"\n"
	if len(reliesOn) > 0 {
		desc += "relies-on: [" + strings.Join(reliesOn, ", ") + "]\n"
	}
	cliJSON[Change](c.t, c.cfg, "automations", "create", name, "--from", programSource(c.t, desc, body))
}

func (c chain) says(name string) (is views.HookView) {
	c.t.Helper()
	return cliJSON[views.HookView](c.t, c.cfg, "automations", "show", name)
}

func (c chain) wants(name string, health runstatus.Health, wontRun string) {
	c.t.Helper()
	is := c.says(name)
	if is.Health != health || !strings.Contains(is.WontRun, wontRun) || (wontRun == "") != (is.WontRun == "") {
		c.t.Fatalf("%s is %q, and says %q: want %q, saying %q", name, is.Health, is.WontRun, health, wontRun)
	}
}

func TestOneThatReliesOnAnotherWaitsUntilItsWell(t *testing.T) {
	c := newChain(t)
	broken := filepath.Join(t.TempDir(), "broken")
	c.adds("report", "echo reported\n", "analysis")
	c.wants("report", runstatus.HealthError, "analysis isn't installed")
	c.adds("analysis", "test ! -e "+broken+"\n", "collector")
	c.adds("collector", "true\n")

	review := mustCLI(t, c.cfg, "automations", "trust", "report", "--check")
	for _, want := range []string{"report relies on it.", "analysis is paused", "analysis relies on it.", "collector is paused"} {
		if !strings.Contains(review, want) {
			t.Errorf("the review doesn't say %q:\n%s", want, review)
		}
	}
	if strings.Count(review, "sha-256") != 3 {
		t.Errorf("the review doesn't show all three programs:\n%s", review)
	}
	on := cliJSON[views.HookView](t, c.cfg, "automations", "trust", "report", "--yes", "--resume")
	if !on.Enabled || !on.Trusted {
		t.Fatalf("turned on: %+v", on)
	}
	if below := c.says("collector"); !below.Trusted || below.Enabled {
		t.Fatalf("one yes trusts all of it, and turns on only the one chosen: %+v", below)
	}
	c.wants("report", runstatus.HealthError, "analysis is paused")
	cliFails(t, c.cfg, "collector is paused", "run", "report")

	mustCLI(t, c.cfg, "automations", "resume", "analysis")
	c.wants("report", runstatus.HealthError, "collector is paused")
	cliFails(t, c.cfg, "collector is paused", "run", "report", "--dry-run")
	mustCLI(t, c.cfg, "automations", "resume", "collector")
	c.wants("report", runstatus.HealthOK, "")
	mustCLI(t, c.cfg, "run", "report")

	must(t, os.WriteFile(broken, nil, 0o600))
	cliFails(t, c.cfg, "", "run", "analysis")
	c.wants("report", runstatus.HealthError, "analysis failed")
	was := c.says("report").LastRun.ID
	cliFails(t, c.cfg, "analysis failed", "run", "report")
	if last := c.says("report").LastRun; last.ID != was {
		t.Fatalf("refused, it left a run of its own: %+v", last)
	}
	must(t, os.Remove(broken))
	mustCLI(t, c.cfg, "run", "analysis")
	c.wants("report", runstatus.HealthOK, "")
	mustCLI(t, c.cfg, "run", "report")

	cliFails(t, c.cfg, "collector is relied on by analysis", "automations", "delete", "collector")
	mustCLI(t, c.cfg, "automations", "delete", "report")
	mustCLI(t, c.cfg, "automations", "delete", "analysis")
}

func TestRelyingOnEachOtherInACircleIsAnErrorOnEach(t *testing.T) {
	c := newChain(t)
	c.adds("a", "true\n", "b")
	c.adds("b", "true\n", "c")
	c.adds("above", "true\n", "a")
	cliFails(t, c.cfg, "c relies on itself, through a, then b", "automations", "create", "c", "--from",
		programSource(t, "executable: ./prog\nwrites: false\nrelies-on: [a]\n", "true\n"))

	c.adds("c", "true\n")
	for _, name := range []string{"above", "c"} {
		mustCLI(t, c.cfg, "automations", "trust", name, "--yes", "--resume")
	}
	for _, name := range []string{"a", "b"} {
		mustCLI(t, c.cfg, "automations", "resume", name)
	}
	c.wants("above", runstatus.HealthOK, "")

	file := filepath.Join(engine.LayoutOf(c.cfg).Automations(), "programs", "c", "automation.yaml")
	written, err := os.ReadFile(file)
	must(t, err)
	must(t, os.WriteFile(file, append(written, "relies-on: [a]\n"...), 0o600))
	enginetest.FilesChanged(t, enginetest.Load(t, c.cfg))
	mustCLI(t, c.cfg, "automations", "trust", "c", "--yes")
	for name, says := range map[string]string{"a": "a relies on itself, through b, then c", "b": "b relies on itself, through c, then a", "c": "c relies on itself, through a, then b"} {
		if is := c.says(name); is.Health != runstatus.HealthError || is.Summary != says {
			t.Errorf("%s is %q: %q", name, is.Health, is.Summary)
		}
		cliFails(t, c.cfg, says, "run", name)
	}
	c.wants("above", runstatus.HealthError, "a relies on itself")

	must(t, os.WriteFile(file, written, 0o600))
	enginetest.FilesChanged(t, enginetest.Load(t, c.cfg))
	mustCLI(t, c.cfg, "automations", "trust", "c", "--yes")
	for deadline := time.Now().Add(5 * time.Second); c.says("above").Health != runstatus.HealthOK; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("with the circle open again: %+v", c.says("above"))
		}
	}
}
