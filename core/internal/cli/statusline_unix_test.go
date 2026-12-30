//go:build unix

package cli

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
)

const (
	myLine       = "printf 'mine & \"yours\"'"
	migratedAsOf = "59"
)

type computer struct {
	t                           *testing.T
	cfg, claude, settings, kept string
}

func aComputer(t *testing.T) computer {
	cfg, claude := enginetest.Fixture(t, nil, nil).Layout.Config(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	return computer{t, cfg, claude, filepath.Join(claude, "settings.json"), filepath.Join(engine.LayoutOf(cfg).Data(), "statusline.json")}
}

func lineOf(command string) string {
	b, _ := json.Marshal(map[string]any{"type": "command", "command": command, "padding": 0})
	return string(b)
}

func wrapping(command, line string) string {
	return command + " usage statusline --" + statusline.WrapsFlag + " " + base64.RawURLEncoding.EncodeToString([]byte(line))
}

func (c computer) runs() string {
	return shellQuote(ok(os.Executable())(c.t)) + " --config " + shellQuote(c.cfg)
}

func (c computer) has(line string) {
	must(c.t, os.WriteFile(c.settings, []byte(`{"model": "opus", "statusLine": `+line+`}`), 0o600))
}

func (c computer) line() string {
	c.t.Helper()
	var is struct {
		StatusLine json.RawMessage `json:"statusLine"`
	}
	must(c.t, json.Unmarshal(ok(os.ReadFile(c.settings))(c.t), &is))
	return string(is.StatusLine)
}

func (c computer) command() string {
	var is struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal([]byte(c.line()), &is)
	return is.Command
}

func (c computer) shows(command string) (shown string, began int) {
	c.t.Helper()
	begun := filepath.Join(c.t.TempDir(), "begun")
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Env = append(os.Environ(), cliEnv+"=1", begunEnv+"="+begun)
	cmd.Stdin = strings.NewReader("{}")
	out, _ := cmd.CombinedOutput()
	b, _ := os.ReadFile(begun)
	return string(out), len(b)
}

func (c computer) installs8_10_0() {
	if !strings.HasSuffix(c.command(), statusline.Marker) {
		must(c.t, os.WriteFile(c.kept, []byte(`{"statusLine": `+c.line()+`}`), 0o600))
	}
	c.has(lineOf(c.runs() + " " + statusline.Marker))
}

func (c computer) upgrades() {
	enginetest.StopDaemon(c.cfg)
	must(c.t, os.WriteFile(engine.LayoutOf(c.cfg).Migrated(), []byte(migratedAsOf), 0o600))
	enginetest.Daemon(c.t, c.cfg)
}

func (c computer) mustShowMine(when string) {
	c.t.Helper()
	if shown, began := c.shows(c.command()); shown != `mine & "yours"` || began != 1 {
		c.t.Fatalf("%s it shows %q, after %d of the app's command began", when, shown, began)
	}
}

func (c computer) mustPutMineBack() {
	c.t.Helper()
	mustCLI(c.t, c.cfg, "usage", "statusline", "uninstall")
	if c.command() != myLine || !strings.Contains(c.line(), `"padding"`) {
		c.t.Fatalf("put back: %s", c.line())
	}
}

func TestAStatusLineComesOutOfGoingBackToAnEarlierVersion(t *testing.T) {
	c := aComputer(t)
	c.has(lineOf(myLine))
	mustCLI(t, c.cfg, "usage", "statusline", "install")
	for range 2 {
		c.installs8_10_0()
		c.mustShowMine("before the upgrade has converted it,")
		c.upgrades()
		c.mustShowMine("upgraded,")
	}
	if _, err := os.Stat(c.kept); err == nil {
		t.Error("the file an earlier version kept it in is still there")
	}
	c.mustPutMineBack()
}

func TestAStatusLineComesOutOfSettingsFromAnotherComputer(t *testing.T) {
	c := aComputer(t)
	c.has(lineOf(wrapping("'/another/computer/s/autono' --config '/its/config.yaml'", lineOf(myLine))))
	c.installs8_10_0()
	c.mustShowMine("before the upgrade has converted it,")
	c.upgrades()
	c.mustShowMine("upgraded,")
	c.mustPutMineBack()
}

func TestTheAppsStatusLineNeverRunsItself(t *testing.T) {
	c := aComputer(t)
	nested := lineOf(myLine)
	for _, by := range []string{"autono", c.runs(), "/opt/my\\ tools/autono", `"/x/y z/autono" --config "$HOME/c.yaml"`, c.runs()} {
		nested = lineOf(wrapping(by, nested))
	}
	c.has(nested)
	c.mustShowMine("nested five deep,")
	c.installs8_10_0()
	c.mustShowMine("nested in the file,")
	mustCLI(t, c.cfg, "usage", "statusline", "install")
	c.mustShowMine("installed over it,")
	c.mustPutMineBack()
	c.has(nested)
	c.mustPutMineBack()

	script := filepath.Join(t.TempDir(), "line.sh")
	calls := c.runs() + " " + statusline.Marker
	for name, runs := range map[string]string{
		"a script that runs the command, which runs the script": script,
		"the same, written another way":                         "sh " + script + " | cat",
		"the command among others":                              calls + "; printf mine",
	} {
		must(t, os.WriteFile(script, []byte("#!/bin/sh\nprintf 'mine '\n"+calls+"\n"+wrapping(c.runs(), lineOf(runs))+"\n"), 0o700))
		must(t, os.WriteFile(c.kept, []byte(`{"statusLine": `+lineOf(runs)+`}`), 0o600))
		for _, command := range []string{calls, wrapping(c.runs(), lineOf(runs))} {
			if shown, began := c.shows(command); !strings.HasPrefix(shown, "mine") || began > 6 {
				t.Errorf("%s: it shows %q, after %s of the app's command began", name, shown, strconv.Itoa(began))
			}
		}
	}
}

func TestAStatusLineIsWrittenWhereItsLinkPoints(t *testing.T) {
	c := aComputer(t)
	dotfiles := filepath.Join(t.TempDir(), "dotfiles")
	must(t, os.MkdirAll(dotfiles, 0o700))
	there := filepath.Join(dotfiles, "claude.json")
	must(t, os.Symlink(there, c.settings))
	c.has(lineOf(myLine))
	c.installs8_10_0()
	c.upgrades()
	c.mustShowMine("upgraded,")
	c.mustPutMineBack()
	if to, err := os.Readlink(c.settings); err != nil || to != there {
		t.Fatalf("the link is now %q (%v)", to, err)
	}
}
