package engine

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
)

type LogsOutput struct {
	Path  string    `json:"path" desc:"Path is the zip."`
	Name  string    `json:"name" desc:"Name is what it's about."`
	Runs  []string  "json:\"runs\" desc:\"Runs are the runs in it (history IDs, as `runs show` takes), newest first.\""
	Files []LogFile `json:"files" desc:"Files are the zip's files."`
}

type LogFile struct {
	Name  string `json:"name"`
	Bytes int    `json:"bytes"`
}

type ReportOutput struct {
	Repo   string      `json:"repo" desc:"Repo is the GitHub repository (owner/name) the report goes to."`
	URL    string      `json:"url" desc:"URL is its new-issue page with the title and body filled in: the\nreporter files it from their own GitHub account."`
	Title  string      `json:"title"`
	Body   string      `json:"body"`
	Logs   *LogsOutput `json:"logs,omitempty" desc:"Logs is the zip to drag onto the issue (--include-logs): GitHub's\nnew-issue page can't be given a file."`
	Opened bool        `json:"opened" desc:"Opened is true when the page was opened in the browser (and the logs\nshown in the file manager); false with --dry-run or when that failed."`
}

type LogOptions struct {
	Runs  int
	Since string
	Noun  string
}

const issueURLMax = 7500

func (o *CommandsOwn) LogsPath(name, out string, now time.Time) (string, error) {
	if out != "" {
		return out, nil
	}
	dir, err := o.reportsFolder(now)
	return filepath.Join(dir, strings.ReplaceAll(name, ":", "-")+"-logs-"+now.Format("2006-01-02T150405")+".zip"), err
}

func (o *CommandsOwn) reportsFolder(now time.Time) (string, error) {
	dir := o.Layout.Reports()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	pruneReports(dir, now)
	return dir, nil
}

func (o *CommandsOwn) BugReport(ctx context.Context, name string, opts LogOptions, title, description string, includeLogs bool, now time.Time) (*ReportOutput, error) {
	repo := product.BugReports
	if repo == "" {
		return nil, said.Errorf("%s takes no bug reports (its build names nowhere to send them): export the logs with `%s` and send them to whoever maintains it", product.Name, said.Cmd(Hooks.Name(), "logs", name))
	}
	var e *exported
	var err error
	if x := (&exportAct{Name: name, LogOptions: opts, Now: now}); includeLogs {
		e, err = o.exportedInto(ctx, x, "")
	} else {
		e, err = o.exported(ctx, x)
	}
	if err != nil {
		return nil, err
	}
	res := &ReportOutput{Repo: repo, Title: strings.TrimSpace(title), Logs: e.Logs}
	if res.Title == "" {
		res.Title = name + ": "
	}
	description = scrub(strings.TrimSpace(description))
	for runs := len(e.Runs); ; runs-- {
		res.Body = e.issueBody(name, opts.Noun, description, runs, res.Logs)
		res.URL = issueURL(repo, res.Title, res.Body)
		if len(res.URL) <= issueURLMax || runs == 0 {
			break
		}
	}
	for len(res.URL) > issueURLMax && description != "" {
		r := []rune(description)
		description = string(r[:len(r)*3/4]) + "…"
		res.Body = e.issueBody(name, opts.Noun, description, 0, res.Logs)
		res.URL = issueURL(repo, res.Title, res.Body)
	}
	return res, nil
}

func issueURL(repo, title, body string) string {
	q := url.Values{"title": {title}, "body": {body}, "labels": {"bug"}}
	return strings.TrimSuffix(product.ReleaseWeb, "/") + "/" + repo + "/issues/new?" + q.Encode()
}

func (e *exported) issueBody(name, noun, description string, runs int, logs *LogsOutput) string {
	var b strings.Builder
	if description == "" {
		description = "<!-- What happened, and what did you expect? -->"
	}
	fmt.Fprintf(&b, "%s\n\n### Where\n\n", description)
	fmt.Fprintf(&b, "- **%s**: `%s`", noun, name)
	if e.Kind != "" {
		fmt.Fprintf(&b, " (%s)", e.Kind)
	}
	fmt.Fprintf(&b, "\n- **app**: %s %s (`%s`), %s/%s\n", product.Name, product.Version, product.Command, prompts.Platform(), runtime.GOARCH)
	if e.Backend != "" {
		fmt.Fprintf(&b, "- **backend**: %s\n", e.Backend)
	}
	if e.Problem != "" {
		fmt.Fprintf(&b, "- **problem**: %s\n", oneLine(e.Problem, 300))
	}
	if runs > 0 {
		b.WriteString("\n### Latest runs\n\n")
		for _, r := range e.Runs[:runs] {
			fmt.Fprintf(&b, "- `%s` (%s): %s", r.ID, r.Origin, r.Outcome)
			if r.Reason != "" {
				fmt.Fprintf(&b, ": %s", scrub(oneLine(r.Reason, 200)))
			}
			b.WriteString("\n")
		}
	}
	if logs != nil {
		fmt.Fprintf(&b, "\n### Logs\n\n<!-- Drag %s here (it's in %s) before submitting. -->\n", filepath.Base(logs.Path), scrub(filepath.Dir(logs.Path)))
	}
	return b.String()
}

func oneLine(s string, width int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > width {
		return string([]rune(s)[:width-1]) + "…"
	}
	return s
}

type exportAct struct {
	Name string
	LogOptions
	Now  time.Time
	Into string
}

type exported struct {
	Kind, Backend, Problem string
	Runs                   []history.Summary
	Logs                   *LogsOutput
}

func (o *CommandsOwn) exported(ctx context.Context, x *exportAct) (*exported, error) {
	return requested[*exported](ctx, o.Client, x, io.Discard)
}

func (o *CommandsOwn) ExportLogs(ctx context.Context, name string, opts LogOptions, out string, now time.Time) (*LogsOutput, error) {
	e, err := o.exportedInto(ctx, &exportAct{Name: name, LogOptions: opts, Now: now}, out)
	if err != nil {
		return nil, err
	}
	return e.Logs, nil
}

func (o *CommandsOwn) exportedInto(ctx context.Context, x *exportAct, out string) (*exported, error) {
	if err := o.stagingAllowed(); err != nil {
		return nil, err
	}
	dir, err := o.reportsFolder(x.Now)
	if err != nil {
		return nil, err
	}
	staged, err := os.CreateTemp(dir, "export-*.zip")
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = staged.Close()
		_ = os.Remove(staged.Name())
	}()
	if x.Into, err = filepath.Abs(staged.Name()); err != nil {
		return nil, err
	}
	e, err := o.exported(ctx, x)
	if err != nil {
		return nil, err
	}
	if e.Logs.Path, err = o.LogsPath(x.Name, out, x.Now); err != nil {
		return nil, err
	}
	saved, err := os.OpenFile(e.Logs.Path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(saved, staged)
	return e, errors.Join(err, saved.Close())
}

func (a *App) export(x *exportAct) (*exported, error) {
	c := &collected{exportAct: x}
	f := history.Filter{Hook: x.Name, Limit: max(x.Runs, 0)}
	var err error
	if x.Since != "" {
		if f.Since, err = ParseSince(x.Since, x.Now); err != nil {
			return nil, err
		}
	}
	if c.Runs, err = history.List(a.Layout.History(), f, a.graph.runsNow()...); err != nil {
		return nil, err
	}
	c.read(a.graph)
	if c.source == "" && len(c.Runs) == 0 {
		return nil, errors.New(c.Problem)
	}
	if x.Into != "" {
		err = c.zip(a)
	}
	return &c.exported, err
}

type collected struct {
	*exportAct
	exported
	source, sourceName string
}

func (c *collected) read(g *graph) {
	d, err := g.app.readAutomation(c.Name)
	if err != nil {
		c.Problem = err.Error()
		if o := g.at(Hooks, c.Name); o != nil {
			if u := o.fromFile().unloaded.Load(); u != nil {
				c.sourceName, c.source = filepath.Base(u.path), u.source
			}
		}
		return
	}
	c.Kind, c.sourceName, c.source = kindText(d.Definition), filepath.Base(d.Path()), d.Source()
	if n := g.automation(c.Name); d.Prompt != nil && n != nil {
		if on := n.provider(); on != nil {
			c.Backend = on.name
		}
	}
}

func (c *collected) zip(a *App) error {
	c.Logs = &LogsOutput{Name: c.Name, Runs: []string{}}
	for _, r := range c.Runs {
		c.Logs.Runs = append(c.Logs.Runs, r.ID)
	}
	f, err := os.OpenFile(c.Into, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	return errors.Join(c.files(a, func(name, text string) error {
		if text == "" {
			return nil
		}
		text = scrub(text)
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: c.Now})
		if err == nil {
			_, err = io.WriteString(w, text)
		}
		c.Logs.Files = append(c.Logs.Files, LogFile{Name: name, Bytes: len(text)})
		return err
	}), zw.Close(), f.Close())
}

func (c *collected) files(a *App, add func(name, text string) error) error {
	if err := errors.Join(add("about.txt", c.text()), add(c.Noun+"/"+c.sourceName, c.source)); err != nil {
		return err
	}
	for _, r := range c.Runs {
		e, err := a.runEntry(r.ID)
		if err != nil {
			return err
		}
		base := "runs/" + strings.TrimPrefix(e.ID, e.Hook+"/")
		var b strings.Builder
		e.WriteText(&b)
		record := ""
		if j, err := json.MarshalIndent(e, "", "  "); err == nil {
			record = string(j) + "\n"
		}
		if err := errors.Join(add(base+".txt", b.String()), add(base+".json", record)); err != nil {
			return err
		}
	}
	since := c.logsFrom()
	daemonLog, err := DaemonLog(since)
	if err != nil {
		daemonLog = fmt.Sprintf("(the daemon's log can't be read: %v)\n", err)
	} else {
		daemonLog = c.logLines(daemonLog, since)
	}
	frontendLog := ""
	switch read, err := os.ReadFile(a.Layout.FrontendLog()); {
	case err == nil:
		frontendLog = c.logLines(string(read), since)
	case !errors.Is(err, fs.ErrNotExist):
		frontendLog = fmt.Sprintf("(can't be read: %v)\n", err)
	}
	return errors.Join(add("logs/daemon.log", daemonLog), add("logs/frontend.log", frontendLog))
}

func (c *collected) text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s (%s) on %s/%s\n", product.Name, product.Version, product.Command, prompts.Platform(), runtime.GOARCH)
	fmt.Fprintf(&b, "%s: %s", c.Noun, c.Name)
	if c.Kind != "" {
		fmt.Fprintf(&b, " (%s)", c.Kind)
	}
	b.WriteString("\n")
	if c.Backend != "" {
		fmt.Fprintf(&b, "backend: %s\n", c.Backend)
	}
	if c.Problem != "" {
		fmt.Fprintf(&b, "problem: %s\n", c.Problem)
	}
	fmt.Fprintf(&b, "exported: %s\n", c.Now.Format(time.RFC3339))
	fmt.Fprintf(&b, "runs: %d (newest first)\n", len(c.Runs))
	for _, r := range c.Runs {
		fmt.Fprintf(&b, "  %s  %s  %s\n", r.ID, r.Origin, r.Outcome)
	}
	b.WriteString("\nWhat looks like a token, key or password is replaced with " + llm.Redacted +
		" and the home folder is written ~. The runs' text and tool results are as they were: read them before sharing.\n")
	return b.String()
}

const logContext = time.Minute

const logLinesMax = 5000

func (c *collected) logsFrom() time.Time {
	if n := len(c.Runs); n > 0 {
		return c.Runs[n-1].StartedAt.Add(-logContext)
	}
	return c.Now.AddDate(0, 0, -7)
}

func (c *collected) logLines(log string, since time.Time) string {
	var kept, entry []string
	timely, about := false, false
	ends := func() {
		if timely && about {
			kept = append(kept, entry...)
		}
		entry, about = nil, false
	}
	sc := bufio.NewScanner(strings.NewReader(log))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if t, ok := lineTime(line); ok {
			ends()
			timely, about = !t.Before(since), c.duringRun(t)
		}
		entry, about = append(entry, line), about || strings.Contains(line, c.Name)
	}
	ends()
	if len(kept) > logLinesMax {
		kept = append([]string{fmt.Sprintf("(%d earlier lines left out)", len(kept)-logLinesMax)}, kept[len(kept)-logLinesMax:]...)
	}
	if len(kept) == 0 {
		return ""
	}
	return strings.Join(kept, "\n") + "\n"
}

func (c *collected) duringRun(t time.Time) bool {
	for _, r := range c.Runs {
		end := c.Now
		if r.FinishedAt != nil {
			end = *r.FinishedAt
		}
		if !t.Before(r.StartedAt.Add(-logContext)) && !t.After(end.Add(logContext)) {
			return true
		}
	}
	return false
}

func lineTime(line string) (time.Time, bool) {
	if len(line) < 19 {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006/01/02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, line[:19], time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func scrub(s string) string {
	s = llm.Redact(s)
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		s = strings.ReplaceAll(s, home, "~")
	}
	return s
}

func ParseSince(s string, now time.Time) (time.Time, error) {
	if n, ok := strings.CutSuffix(s, "d"); ok {
		var days int
		if _, err := fmt.Sscanf(n, "%d", &days); err == nil && days >= 0 {
			return now.AddDate(0, 0, -days), nil
		}
	}
	if d, err := time.ParseDuration(s); err == nil && d >= 0 {
		return now.Add(-d), nil
	}
	if t, err := time.ParseInLocation("2006-01-02", s, now.Location()); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("--since %q: want a duration (7d, 12h) or a date (2026-11-17)", s)
}

const reportsKept = 7 * 24 * time.Hour

func pruneReports(dir string, now time.Time) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > reportsKept {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func (o *CommandsOwn) RunReport(e *history.Entry, now time.Time) (string, error) {
	dir, err := o.reportsFolder(now)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, strings.NewReplacer("/", "_", ":", "_").Replace(e.ID)+".txt")
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	e.WriteText(f)
	return path, f.Close()
}
