//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type daysKept struct {
	*testing.T
	a      *engine.CommandsOwn
	cfg    string
	folder string
}

func keepingDays(t *testing.T) daysKept {
	t.Helper()
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	addDataset(t, cfg, "days")
	enginetest.AddProgram(t, a, "diary", "executable: ./prog\nwrites: true\ndatasets: [days]\n", "true\n", true)
	if out, err := writesDay(t, cfg, "days/mon.json", `{"text": "a"}`); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return daysKept{t, a, cfg, string(a.Layout.DatasetFiles("days"))}
}

func (d daysKept) is() (health runstatus.Health, problems string) {
	d.Helper()
	found := cliJSON[views.DatasetView](d.T, d.cfg, "datasets", "show", "days").Problems
	if len(found) == 0 {
		return runstatus.HealthOK, ""
	}
	return found[0].Health, problemsSaid(found)
}

func (d daysKept) becomes(source, script string) {
	d.Helper()
	mustCLI(d.T, d.cfg, "datasets", "update", "days", "--from", routineFiles(d.T, datasets.File, source, "migrate", script))
	mustCLI(d.T, d.cfg, "datasets", "trust", "days", "--yes")
}

func (d daysKept) holds() (files []string) {
	d.Helper()
	for _, f := range cliJSON[[]datasets.Entry](d.T, d.cfg, "datasets", "files", "list", "days") {
		files = append(files, f.Path)
	}
	return files
}

func (d daysKept) whileStopped(do func()) {
	d.Helper()
	enginetest.StopDaemon(d.cfg)
	do()
	enginetest.Daemon(d.T, d.cfg)
	enginetest.FilesChanged(d.T, d.a)
}

func (d daysKept) puts(file, content string, age time.Duration) {
	d.Helper()
	at, written := filepath.Join(d.folder, file), time.Now().Add(-age)
	must(d.T, os.MkdirAll(filepath.Dir(at), 0o700))
	must(d.T, os.WriteFile(at, []byte(content), 0o600))
	must(d.T, os.Chtimes(at, written, written))
}

var daysThatSay = strings.NewReplacer("version: 1", "version: 2\nmigrate: ./migrate", "text", "said").Replace(daysDataset)

func TestANewVersionConvertsWhatsThereOnceAndNothingUsesItMeanwhile(t *testing.T) {
	d := keepingDays(t)
	ran, goOn := filepath.Join(t.TempDir(), "ran"), filepath.Join(t.TempDir(), "go-on")
	script := "echo ran >> '" + ran + "'\nwhile [ ! -e '" + goOn + "' ]; do sleep 0.05; done\nsed s/text/said/ days/mon.json > new && mv new days/mon.json\n"
	mustCLI(t, d.cfg, "datasets", "update", "days", "--from", routineFiles(t, datasets.File, daysThatSay, "migrate", script))
	if out := mustCLI(t, d.cfg, "datasets", "trust", "days", "--check"); !strings.Contains(out, "runs a migrate script now") {
		t.Fatalf("its review leaves out the script:\n%s", out)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("it ran before it's trusted")
	}
	trusted := make(chan error, 1)
	go func() {
		_, err := cli(t, d.cfg, "datasets", "trust", "days", "--yes")
		trusted <- err
	}()
	if is := waitFor(t, func() string { raw, _ := os.ReadFile(ran); return string(raw) }, "ran\n"); is != "ran\n" {
		t.Fatalf("it ran: %q", is)
	}
	cliFails(t, d.cfg, "is converting what's in it from version 1 to 2", "run", "diary")
	cliFails(t, d.cfg, "is converting what's in it from version 1 to 2", "datasets", "files", "read", "days", "days/mon.json")
	if health, is := d.is(); health != runstatus.HealthAttention {
		t.Fatalf("while it's converted: %s, %s", health, is)
	}
	d.puts("v1/days/tue.json", `{"text": "b"}`, 0)
	must(t, os.WriteFile(goOn, nil, 0o600))
	must(t, <-trusted)
	aside := filepath.Join(d.folder, "set-aside", "v1", "days", "tue.json")
	if health, is := d.is(); health != runstatus.HealthError || !strings.Contains(is, "set aside a file that doesn't fit: v1/days/tue.json is of another version") {
		t.Fatalf("with a file written past it while it was converted: %s, %s", health, is)
	}
	must(t, os.Remove(aside))
	if out := mustCLI(t, d.cfg, "datasets", "files", "read", "days", "days/mon.json"); out != `{"said": "a"}` {
		t.Fatalf("read %q", out)
	}
	mustCLI(t, d.cfg, "run", "diary")
	if copied, _ := filepath.Glob(filepath.Join(d.folder, "copies", "v1-*", "files", "days", "mon.json")); len(copied) != 1 {
		t.Fatalf("its copies: %v", copied)
	}
	mustCLI(t, d.cfg, "datasets", "update", "days", "--from", routineFiles(t, datasets.File, daysDataset, "", ""))
	must(t, os.RemoveAll(filepath.Join(d.folder, "v2")))
	d.puts("v1/days/mon.json", `{"text": "a"}`, time.Hour)
	mustCLI(t, d.cfg, "datasets", "trust", "days", "--yes")
	if health, is := d.is(); health != runstatus.HealthOK {
		t.Fatalf("once it's put back as it was: %s, %s", health, is)
	}
	d.becomes(daysThatSay, script)
	if out := mustCLI(t, d.cfg, "datasets", "files", "read", "days", "days/mon.json"); out != `{"said": "a"}` {
		t.Fatalf("converted a second time, it reads %q", out)
	}
	d.whileStopped(func() {})
	if raw, _ := os.ReadFile(ran); string(raw) != "ran\nran\n" {
		t.Fatalf("it ran: %q", raw)
	}
}

func TestADaemonStoppedJustAfterAConversionTookEffectFinishesIt(t *testing.T) {
	d := keepingDays(t)
	d.puts("v1/days/mon.json", `{"text": "a"}`, time.Hour)
	d.puts("v1/days/tue.json", `{"text": "b"}`, time.Hour)
	ran := filepath.Join(t.TempDir(), "ran")
	mustCLI(t, d.cfg, "datasets", "update", "days", "--from", routineFiles(t, datasets.File, daysThatSay, "migrate", "touch '"+ran+"'\nexit 1\n"))
	copied := filepath.Join("copies", "v1-20261229T120000.000Z", "files", "days")
	d.whileStopped(func() {
		must(t, os.MkdirAll(filepath.Join(d.folder, copied), 0o700))
		for _, day := range []string{"mon.json", "tue.json"} {
			d.puts(filepath.Join(copied, day), `{"text": "a"}`, time.Hour)
			info := ok(os.Stat(filepath.Join(d.folder, "v1", "days", day)))(t)
			must(t, os.Chtimes(filepath.Join(d.folder, copied, day), info.ModTime(), info.ModTime()))
			d.puts("v2/days/"+day, `{"said": "a"}`, time.Hour)
		}
	})
	mustCLI(t, d.cfg, "datasets", "trust", "days", "--yes")
	mustCLI(t, d.cfg, "run", "diary")
	left := func() string {
		in, _ := filepath.Glob(filepath.Join(d.folder, "v1", "days", "*"))
		return strings.Join(in, " ")
	}
	if is := waitFor(t, left, ""); is != "" {
		t.Fatalf("version 1 still holds %s", is)
	}
	enginetest.FilesChanged(t, d.a)
	if health, is := d.is(); health != runstatus.HealthOK || !slices.Equal(d.holds(), []string{"days/mon.json", "days/tue.json"}) {
		t.Fatalf("started again: %s, %s", health, is)
	}
	if raw, _ := os.ReadFile(filepath.Join(d.folder, copied, "tue.json")); string(raw) != `{"text": "b"}` {
		t.Fatalf("its copy has %s, not the original", raw)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("it converted them again")
	}
}

func TestAConversionThatFailsIsRedUntilItsPutRight(t *testing.T) {
	d := keepingDays(t)
	d.becomes(daysThatSay, "echo no >&2\nexit 1\n")
	if health, is := d.is(); health != runstatus.HealthError || !strings.Contains(is, "can't convert what's in the dataset days: its migrate script failed: it exited with status 1: no") {
		t.Fatalf("once it failed: %s, %s", health, is)
	}
	cliFails(t, d.cfg, "can't convert", "run", "diary")
	d.becomes(daysDataset, "")
	if health, is := d.is(); health != runstatus.HealthOK || !slices.Equal(d.holds(), []string{"days/mon.json"}) {
		t.Fatalf("with its version put back: %s, %s", health, is)
	}
	d.becomes(daysThatSay, "exit 1\n")
	d.becomes(daysThatSay, "sed s/text/said/ days/mon.json > new && mv new days/mon.json\n")
	if _, is := d.is(); is != "" || !slices.Equal(d.holds(), []string{"days/mon.json"}) {
		t.Fatalf("with its script put right: %s", is)
	}
}

func TestRulesThatChangeWithNoNewVersionMoveNothing(t *testing.T) {
	d := keepingDays(t)
	d.puts("v1/days/mon.json", `{"text": "a"}`, time.Hour)
	d.becomes(strings.Replace(daysDataset, "properties: {", "properties: {mood: {type: string}, ", 1), "")
	mustCLI(t, d.cfg, "run", "diary")
	d.becomes(strings.Replace(daysDataset, "[text]", "[text, mood]", 1), "")
	for range 2 {
		if health, is := d.is(); health != runstatus.HealthError || !strings.Contains(is, "holds a file that doesn't fit: days/mon.json") {
			t.Fatalf("with rules that what's there doesn't fit: %s, %s", health, is)
		}
		cliFails(t, d.cfg, "doesn't fit", "run", "diary")
		d.whileStopped(func() {})
	}
	if _, err := os.Stat(filepath.Join(d.folder, "v1", "days", "mon.json")); err != nil {
		t.Fatal(err)
	}
	d.becomes(daysDataset, "")
	if _, is := d.is(); is != "" {
		t.Fatalf("with its rules put back: %s", is)
	}
	mustCLI(t, d.cfg, "run", "diary")
}

func TestWhatGotAroundADatasetIsSetAsideAndWhatsOverIsDeleted(t *testing.T) {
	d := keepingDays(t)
	d.becomes(strings.Replace(daysDataset, "keep: forever", "keep: 2d", 1), "")
	d.whileStopped(func() {
		d.puts("v1/days/old.json", `{"text": "a"}`, 72*time.Hour)
		d.puts("v1/days/stray.json", `{"text": 1}`, time.Hour)
	})
	aside := filepath.Join(d.folder, "set-aside", "v1", "days", "stray.json")
	waitFor(t, func() string { health, _ := d.is(); return string(health) }, string(runstatus.HealthError))
	if health, is := d.is(); health != runstatus.HealthError || !strings.Contains(is, "set aside a file that doesn't fit: days/stray.json doesn't fit day") {
		t.Fatalf("with one set aside: %s, %s", health, is)
	}
	if is := waitFor(t, func() string { return strings.Join(d.holds(), " ") }, "days/mon.json"); is != "days/mon.json" {
		t.Fatalf("it holds %s", is)
	}
	mustCLI(t, d.cfg, "run", "diary")
	over := time.Now().Add(-72 * time.Hour)
	must(t, os.Chtimes(aside, over, over))
	d.whileStopped(func() {})
	if is := waitFor(t, func() string { health, _ := d.is(); return string(health) }, string(runstatus.HealthOK)); is != string(runstatus.HealthOK) {
		t.Fatalf("once its time is over it's %s", is)
	}
	if health, is := d.is(); health != runstatus.HealthOK {
		t.Fatalf("once it's gone: %s, %s", health, is)
	}
}
