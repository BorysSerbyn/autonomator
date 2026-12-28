//go:build unix

package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
)

func TestAnEventThatWaitsAsTheDaemonIsKilledRunsOnceAfterIt(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg, dir := a.Layout.Config(), t.TempDir()
	printed, acted, goes := filepath.Join(dir, "printed"), filepath.Join(dir, "acted"), filepath.Join(dir, "goes")
	daemon := func() (kill func()) {
		t.Helper()
		cmd := exec.Command(ok(os.Executable())(t), "--config", cfg, "daemon")
		cmd.Env = append(os.Environ(), cliEnv+"=1")
		must(t, cmd.Start())
		kill = func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		t.Cleanup(kill)
		if got := waitFor(t, func() string {
			if strings.Contains(mustCLI(t, cfg, "status"), "the daemon isn't running") {
				return "down"
			}
			return "up"
		}, "up"); got != "up" {
			t.Fatal("the daemon never answered")
		}
		return kill
	}
	prints := func(ids ...string) {
		var lines strings.Builder
		for _, id := range ids {
			lines.WriteString(`{"id":"` + id + `","type":"came"}` + "\n")
		}
		must(t, os.WriteFile(printed, []byte(lines.String()), 0o600))
	}
	says := func(want string) {
		t.Helper()
		if got := waitFor(t, func() string {
			b, _ := os.ReadFile(acted)
			return strings.Join(strings.Fields(string(b)), " ")
		}, want); got != want {
			t.Fatalf("it acted on %q, want %q\n%s", got, want, mustCLI(t, cfg, "runs"))
		}
	}

	recorded := func(want string) {
		t.Helper()
		if got := waitFor(t, func() string {
			var is []string
			for _, r := range ok(history.List(a.Layout.History(), history.Filter{Hook: "acts"}))(t) {
				is = append(is, r.Occurrence+" "+string(r.Outcome))
			}
			return strings.Join(is, ", ")
		}, want); got != want {
			t.Fatalf("recorded %s, want %s", got, want)
		}
	}

	prints("a", "b", "c")
	kill := daemon()
	enginetest.AddStream(t, a, "cal", "executable: ./watch\nmode: live\n", "cat '"+printed+"'\nexec sleep 1000\n", true)
	enginetest.AddProgram(t, a, "acts", "executable: ./prog\nwrites: false\non: {stream: cal}\n", "sed 's/.*\"id\":\"\\([a-z]*\\)\".*/\\1/' >> '"+acted+"'\nwhile [ ! -e '"+goes+"' ]; do sleep 0.02; done\n", true)
	says("a")
	if got := waitFor(t, func() string {
		b, _ := os.ReadFile(a.Layout.StateOf("automation:acts"))
		return strconv.FormatBool(len(b) > 0 && !strings.Contains(string(b), `"paused"`))
	}, "true"); got != "true" {
		t.Fatal("that it isn't paused was never saved")
	}
	if got := waitFor(t, func() string {
		heard, _ := filepath.Glob(filepath.Join(a.Layout.StreamLog("cal"), "*.json"))
		return strings.Repeat("|", len(heard))
	}, "|||"); got != "|||" {
		t.Fatalf("heard %s", got)
	}
	kill()
	heardOf := map[string]string{}
	for _, path := range ok(filepath.Glob(filepath.Join(a.Layout.StreamLog("cal"), "*.json")))(t) {
		var heard struct{ Event string }
		must(t, json.Unmarshal(ok(os.ReadFile(path))(t), &heard))
		heardOf[heard.Event] = path
	}
	asBeforeItRan := strings.ReplaceAll(string(ok(os.ReadFile(heardOf["b"]))(t)), `"b"`, `"a"`)
	must(t, os.WriteFile(heardOf["a"], []byte(asBeforeItRan), 0o600))
	must(t, os.WriteFile(goes, nil, 0o600))
	kill = daemon()
	says("a b c")
	recorded("cal:c success, cal:b success, cal:a failed")
	kill()
	prints("a", "b", "c", "d")
	daemon()
	says("a b c d")

	recorded("cal:d success, cal:c success, cal:b success, cal:a failed")
}
