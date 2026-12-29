//go:build unix

package cli

import (
	"archive/zip"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/cli/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func logTime(t time.Time) string { return t.Local().Format("2006-01-02 15:04:05") }

func withDaemonLog(t *testing.T, text string) {
	t.Helper()
	swap(t, &engine.DaemonLog, func(time.Time) (string, error) { return text, nil })
}

func readZip(t *testing.T, path string) map[string]string {
	t.Helper()
	r := ok(zip.OpenReader(path))(t)
	defer func() { _ = r.Close() }()
	out := map[string]string{}
	for _, f := range r.File {
		rc := ok(f.Open())(t)
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

func saveRun(t *testing.T, a *engine.CommandsOwn, name string, started time.Time, outcome runstatus.Outcome, reason string) string {
	t.Helper()
	done := started.Add(30 * time.Second)
	return enginetest.SaveRun(t, a, history.Entry{Run: runstatus.Run{Hook: name, Origin: occurrence.Manual, StartedAt: started, FinishedAt: &done, Outcome: outcome, Reason: reason}})
}

func TestRoutineLogs(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue", "other": "queue"}, nil)
	cfg := a.Layout.Config()
	home, _ := os.UserHomeDir()
	now := time.Now().Truncate(time.Second)
	saveRun(t, a, "standup", now.Add(-3*time.Hour), runstatus.OutcomeSuccess, "")
	failed := saveRun(t, a, "standup", now.Add(-2*time.Hour), runstatus.OutcomeFailed,
		"slack said invalid_auth for token=xoxb-1234567890-abcdefghij in "+home+"/notes")
	latest := saveRun(t, a, "standup", now.Add(-time.Hour), runstatus.OutcomeSuccess, "")
	during := now.Add(-2*time.Hour + 10*time.Second)
	withDaemonLog(t, logTime(now.Add(-4*time.Hour))+" standup: before the runs asked for\n"+logTime(during)+" other: running alongside it\n"+
		logTime(now)+" turned red: plugin:cal\n    with it: automation:other, automation:standup\n"+logTime(now)+" turned red: plugin:mail\n    with it: automation:other\n")

	enginetest.Daemon(t, cfg)
	res := cliJSON[engine.LogsOutput](t, cfg, "routines", "logs", "standup", "--runs", "2")
	if !slices.Equal(res.Runs, []string{latest, failed}) {
		t.Fatalf("runs: %+v", res)
	}
	files := readZip(t, res.Path)
	all := ""
	for _, f := range res.Files {
		all += files[f.Name]
	}
	if len(files) != len(res.Files) || !strings.Contains(files["automation/standup.prompt"], "Go. {{> memories}}") ||
		!strings.Contains(files["about.txt"], "automation: standup (a prompt)") {
		t.Errorf("files: %v", res.Files)
	}
	if strings.Contains(all, "xoxb-1234567890") || strings.Contains(all, home) || !strings.Contains(all, "[redacted]") || !strings.Contains(all, "~/notes") {
		t.Errorf("a token or the home folder isn't hidden:\n%s", all)
	}
	if logged := files["logs/daemon.log"]; !strings.Contains(logged, "plugin:cal\n    with it: automation:other, automation:standup\n") || strings.Contains(logged, "plugin:mail") {
		t.Errorf("what it turned red with is there whole, and what it had no part in isn't:\n%s", logged)
	}
	cliFails(t, cfg, "", "routines", "logs", "nobody")
}

func TestRoutineReport(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	failed := saveRun(t, a, "standup", time.Now().Add(-time.Hour), runstatus.OutcomeFailed, "the model gave up")
	enginetest.Daemon(t, cfg)
	swap(t, &product.BugReports, "")
	cliFails(t, cfg, "takes no bug reports", "routines", "report", "standup", "--dry-run")
	product.BugReports = "me/app"
	r := cliJSON[engine.ReportOutput](t, cfg, "routines", "report", "standup", "--dry-run", "--title", "Posts twice", "--description", "It posted twice.")
	u, err := url.Parse(r.URL)
	if err != nil || !strings.HasPrefix(r.URL, product.ReleaseWeb+"/me/app/issues/new?") || r.Opened || u.Query().Get("title") != "Posts twice" {
		t.Fatalf("%+v %v", r, err)
	}
	if !strings.Contains(r.Body, "It posted twice.") || !strings.Contains(r.Body, "`"+failed+"` (manual): failed: the model gave up") {
		t.Errorf("the body:\n%s", r.Body)
	}
	var opened, shown []string
	swap(t, &browser.Open, func(s string) error { opened = append(opened, s); return nil })
	swap(t, &browser.Reveal, func(s string) error { shown = append(shown, s); return nil })
	r = cliJSON[engine.ReportOutput](t, cfg, "routines", "report", "standup", "--include-logs")
	if !r.Opened || !slices.Equal(opened, []string{r.URL}) || !slices.Equal(shown, []string{r.Logs.Path}) {
		t.Errorf("opened %v, shown %v: %+v", opened, shown, r)
	}
	r = cliJSON[engine.ReportOutput](t, cfg, "routines", "report", "standup", "--dry-run", "--description", strings.Repeat("It broke. ", 2000))
}

func TestLogsOfARoutineOnEvents(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.AddHook(t, a, "meet", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: cal}\n", "true\n", false)
	run := saveRun(t, a, "meet", time.Now().Add(-time.Hour), runstatus.OutcomeFailed, "exit 1")
	enginetest.Daemon(t, cfg)
	res := cliJSON[engine.LogsOutput](t, cfg, "routines", "logs", "meet")
	if !slices.Equal(res.Runs, []string{run}) || !strings.Contains(readZip(t, res.Path)["about.txt"], "automation: meet (a program on events)") {
		t.Fatalf("%+v", res)
	}
	path := automations.Path(a.Layout.Automations(), "meet")
	must(t, os.WriteFile(path, []byte("executable: [\n"), 0o600))
	enginetest.FilesChanged(t, a)
	files := readZip(t, cliJSON[engine.LogsOutput](t, cfg, "routines", "logs", "meet").Path)
	if files["automation/automation.yaml"] != "executable: [\n" || !strings.Contains(files["about.txt"], "problem: ") {
		t.Fatalf("the logs of one that doesn't load: %v", files)
	}
}
