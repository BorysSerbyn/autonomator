package engine

import (
	"archive/zip"
	"bufio"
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

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
)

type LogsOutput struct {
	Path  string    `json:"path" desc:"Path is the zip."`
	Name  string    `json:"name" desc:"Name is the routine's or hook's."`
	Hook  bool      `json:"hook,omitempty" desc:"Hook is true for a hook's logs."`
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
}

const issueURLMax = 7500

type reported struct{ group, name string }

func (s reported) hook() bool { return hookGroup(s.group) }

func (s reported) noun() string {
	if s.hook() {
		return "hook"
	}
	return "routine"
}

func (a *App) LogsPath(group, name, out string, now time.Time) (string, error) {
	if out != "" {
		return out, nil
	}
	dir := a.Layout.Reports()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	pruneReports(dir, now)
	prefix := ""
	if hookGroup(group) {
		prefix = "hook-"
	}
	return filepath.Join(dir, prefix+strings.ReplaceAll(name, ":", "-")+"-logs-"+now.Format("2006-01-02T150405")+".zip"), nil
}

func (a *App) BugReport(group, name string, o LogOptions, title, description string, includeLogs bool, now time.Time) (*ReportOutput, error) {
	s := reported{group, name}
	repo := product.BugReports
	if repo == "" {
		return nil, fmt.Errorf("%s takes no bug reports (its build names nowhere to send them): export the logs with `%s %ss logs %s` "+
			"and send them to whoever maintains it", product.Name, product.Command, s.noun(), s.name)
	}
	c, err := a.collect(s, o, now)
	if err != nil {
		return nil, err
	}
	res := &ReportOutput{Repo: repo, Title: strings.TrimSpace(title)}
	if res.Title == "" {
		res.Title = s.name + ": "
	}
	if includeLogs {
		if res.Logs, err = c.write(a, ""); err != nil {
			return nil, err
		}
	}
	description = scrub(strings.TrimSpace(description))
	for runs := len(c.runs); ; runs-- {
		res.Body = issueBody(c, description, runs, res.Logs)
		res.URL = issueURL(repo, res.Title, res.Body)
		if len(res.URL) <= issueURLMax || runs == 0 {
			break
		}
	}
	for len(res.URL) > issueURLMax && description != "" {
		r := []rune(description)
		description = string(r[:len(r)*3/4]) + "…"
		res.Body = issueBody(c, description, 0, res.Logs)
		res.URL = issueURL(repo, res.Title, res.Body)
	}
	return res, nil
}

func issueURL(repo, title, body string) string {
	q := url.Values{"title": {title}, "body": {body}, "labels": {"bug"}}
	return strings.TrimSuffix(product.ReleaseWeb, "/") + "/" + repo + "/issues/new?" + q.Encode()
}

func issueBody(c *collected, description string, runs int, logs *LogsOutput) string {
	var b strings.Builder
	if description == "" {
		description = "<!-- What happened, and what did you expect? -->"
	}
	fmt.Fprintf(&b, "%s\n\n### Where\n\n", description)
	fmt.Fprintf(&b, "- **%s**: `%s`", c.subject.noun(), c.subject.name)
	if c.kind != "" {
		fmt.Fprintf(&b, " (%s)", c.kind)
	}
	fmt.Fprintf(&b, "\n- **app**: %s %s (`%s`), %s/%s\n", product.Name, product.Version, product.Command, routines.Platform(), runtime.GOARCH)
	if c.backend != "" {
		fmt.Fprintf(&b, "- **backend**: %s\n", c.backend)
	}
	if c.problem != "" {
		fmt.Fprintf(&b, "- **problem**: %s\n", oneLine(c.problem, 300))
	}
	if runs > 0 {
		b.WriteString("\n### Latest runs\n\n")
		for _, r := range c.runs[:runs] {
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

type collected struct {
	subject                reported
	now                    time.Time
	kind, backend, problem string
	source, sourceName     string
	runs                   []history.Summary
	entries                []*history.Entry
}

func (a *App) collect(s reported, o LogOptions, now time.Time) (*collected, error) {
	c := &collected{subject: s, now: now}
	f := history.Filter{Routine: s.name}
	if o.Since != "" {
		var err error
		if f.Since, err = ParseSince(o.Since, now); err != nil {
			return nil, err
		}
	}
	all, err := history.List(a.Layout.History(), f)
	if err != nil {
		return nil, err
	}
	for _, r := range all {
		if r.Hook == s.hook() && (o.Runs <= 0 || len(c.runs) < o.Runs) {
			c.runs = append(c.runs, r)
		}
	}
	x, findErr := a.FindIn(s.group, s.name)
	if findErr != nil && len(c.runs) == 0 {
		return nil, findErr
	}
	if findErr != nil {
		c.problem = findErr.Error()
	} else {
		c.source, c.sourceName = x.Source(), filepath.Base(x.Path())
		c.kind = "LLM " + s.noun()
		if x.Kind() == KindProgram {
			c.kind = "program"
			if s.hook() {
				c.kind = "program hook"
			}
		}
	}
	if c.kind != "program" && c.kind != "program hook" {
		if b, err := a.Backend(); err == nil {
			c.backend = b.Name()
		}
	}
	for _, r := range c.runs {
		e, err := history.Get(a.Layout.History(), r.ID)
		if err != nil {
			return nil, err
		}
		c.entries = append(c.entries, e)
	}
	return c, nil
}

func (a *App) ExportLogs(group, name string, o LogOptions, out string, now time.Time) (*LogsOutput, error) {
	c, err := a.collect(reported{group, name}, o, now)
	if err != nil {
		return nil, err
	}
	return c.write(a, out)
}

func (c *collected) write(a *App, out string) (*LogsOutput, error) {
	out, err := a.LogsPath(c.subject.group, c.subject.name, out, c.now)
	if err != nil {
		return nil, err
	}
	files := c.files(a)
	f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	zw := zip.NewWriter(f)
	res := &LogsOutput{Path: out, Name: c.subject.name, Hook: c.subject.hook(), Runs: []string{}}
	for _, file := range files {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: file.name, Method: zip.Deflate, Modified: c.now})
		if err == nil {
			_, err = w.Write([]byte(file.text))
		}
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		res.Files = append(res.Files, LogFile{Name: file.name, Bytes: len(file.text)})
	}
	for _, r := range c.runs {
		res.Runs = append(res.Runs, r.ID)
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		return nil, err
	}
	return res, f.Close()
}

type namedText struct{ name, text string }

func (c *collected) files(a *App) []namedText {
	var files []namedText
	add := func(name, text string) {
		if text != "" {
			files = append(files, namedText{name, scrub(text)})
		}
	}
	add("about.txt", c.about())
	if c.source != "" {
		add(c.subject.noun()+"/"+c.sourceName, c.source)
	}
	for _, e := range c.entries {
		base := "runs/" + strings.TrimPrefix(e.ID, e.Routine+"/")
		var b strings.Builder
		WriteRun(&b, e)
		add(base+".txt", b.String())
		if j, err := json.MarshalIndent(e, "", "  "); err == nil {
			add(base+".json", string(j)+"\n")
		}
	}
	since := c.since()
	sched, err := SchedulerLog(since)
	if err != nil {
		sched = fmt.Sprintf("(the scheduler's log can't be read: %v)\n", err)
	} else {
		sched = c.logLines(sched, since)
	}
	add("logs/scheduler.log", sched)
	for _, l := range []struct{ name, path string }{
		{"logs/start.log", a.Layout.StartLog()}, {"logs/frontend.log", a.Layout.FrontendLog()},
	} {
		if b, err := os.ReadFile(l.path); err == nil {
			add(l.name, c.logLines(string(b), since))
		} else if !errors.Is(err, fs.ErrNotExist) {
			add(l.name, fmt.Sprintf("(can't be read: %v)\n", err))
		}
	}
	return files
}

func (c *collected) about() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s (%s) on %s/%s\n", product.Name, product.Version, product.Command, routines.Platform(), runtime.GOARCH)
	fmt.Fprintf(&b, "%s: %s", c.subject.noun(), c.subject.name)
	if c.kind != "" {
		fmt.Fprintf(&b, " (%s)", c.kind)
	}
	b.WriteString("\n")
	if c.backend != "" {
		fmt.Fprintf(&b, "backend: %s\n", c.backend)
	}
	if c.problem != "" {
		fmt.Fprintf(&b, "problem: %s\n", c.problem)
	}
	fmt.Fprintf(&b, "exported: %s\n", c.now.Format(time.RFC3339))
	fmt.Fprintf(&b, "runs: %d (newest first)\n", len(c.runs))
	for _, r := range c.runs {
		fmt.Fprintf(&b, "  %s  %s  %s\n", r.ID, r.Origin, r.Outcome)
	}
	b.WriteString("\nWhat looks like a token, key or password is replaced with " + llm.Redacted +
		" and the home folder is written ~. The runs' text and tool results are as they were: read them before sharing.\n")
	return b.String()
}

const logContext = time.Minute

const logLinesMax = 5000

func (c *collected) since() time.Time {
	if n := len(c.runs); n > 0 {
		return c.runs[n-1].StartedAt.Add(-logContext)
	}
	return c.now.AddDate(0, 0, -7)
}

func (c *collected) logLines(log string, since time.Time) string {
	var kept []string
	keep := false
	sc := bufio.NewScanner(strings.NewReader(log))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if t, ok := lineTime(line); ok {
			keep = !t.Before(since) && (c.duringRun(t) || strings.Contains(line, c.subject.name))
		}
		if keep {
			kept = append(kept, line)
		}
	}
	if len(kept) > logLinesMax {
		kept = append([]string{fmt.Sprintf("(%d earlier lines left out)", len(kept)-logLinesMax)}, kept[len(kept)-logLinesMax:]...)
	}
	if len(kept) == 0 {
		return ""
	}
	return strings.Join(kept, "\n") + "\n"
}

func (c *collected) duringRun(t time.Time) bool {
	for _, r := range c.runs {
		end := c.now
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

func (a *App) RunReport(e *history.Entry, now time.Time) (string, error) {
	dir := a.Layout.Reports()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	pruneReports(dir, now)
	path := filepath.Join(dir, strings.NewReplacer("/", "_", ":", "_").Replace(e.ID)+".txt")
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	WriteRun(f, e)
	return path, f.Close()
}

func WriteRun(w io.Writer, e *history.Entry) {
	fmt.Fprintf(w, "%s\n", e.ID)
	fmt.Fprintf(w, "  trigger   %s\n", e.Origin)
	if e.For != nil && e.Origin != occurrence.Manual {
		fmt.Fprintf(w, "  for       %s\n", e.For.Local().Format("Mon Jan 2 15:04"))
	}
	fmt.Fprintf(w, "  started   %s\n", e.StartedAt.Local().Format("Mon Jan 2 15:04:05"))
	if e.FinishedAt != nil {
		fmt.Fprintf(w, "  finished  %s (%s)\n", e.FinishedAt.Local().Format("15:04:05"), e.FinishedAt.Sub(e.StartedAt).Round(time.Second))
	}
	fmt.Fprintf(w, "  outcome   %s\n", e.Outcome)
	if e.Result != nil && e.Result.Output != nil {
		if b, err := json.MarshalIndent(e.Result.Output, "            ", "  "); err == nil {
			fmt.Fprintf(w, "  output    %s\n", b)
		}
	}
	if e.SessionID != "" {
		fmt.Fprintf(w, "  session   %s\n", e.SessionID)
	}
	if e.Reason != "" {
		fmt.Fprintf(w, "  reason    %s\n", e.Reason)
	}
	for _, k := range []string{"today", "since"} {
		if v, ok := e.Inputs[k]; ok {
			fmt.Fprintf(w, "  %-9s %v\n", k, v)
		}
	}
	if p := e.Program; p != nil {
		fmt.Fprintf(w, "\n[program · exit %d]\n", p.ExitCode)
		if p.Summary != "" {
			fmt.Fprintf(w, "  summary   %s\n", p.Summary)
		}
		if out := strings.TrimSpace(p.Output); out != "" {
			fmt.Fprintf(w, "\n%s\n", out)
		}
		if p.OutputTruncated {
			fmt.Fprintln(w, "[output past this isn't kept]")
		}
		for _, n := range p.Notified {
			fmt.Fprintf(w, "  notified  %s\n", n)
		}
		for _, n := range p.NotifyProblems {
			fmt.Fprintf(w, "  notify    %s\n", n)
		}
	}
	r := e.Result
	if r == nil {
		return
	}
	fmt.Fprintf(w, "\n[%s]\n", r.Summary())
	if r.Case != "" {
		fmt.Fprintf(w, "  case      %s\n", r.Case)
	}
	if r.Evidence != "" {
		fmt.Fprintf(w, "  evidence  %s\n", r.Evidence)
	}
	if len(r.Calls) > 0 {
		writeCalls(w, r.Calls)
	} else {
		for _, wr := range r.Writes {
			status := "done"
			switch {
			case r.DryRun:
				status = "intercepted (dry run)"
			case wr.Error != "":
				status = "failed: " + wr.Error
			}
			fmt.Fprintf(w, "  write %s: %s\n", wr.Tool, status)
		}
	}
	if text := strings.TrimSpace(r.Text); text != "" {
		fmt.Fprintf(w, "\n%s\n", text)
	}
}

func writeCalls(w io.Writer, calls []llm.Call) {
	fmt.Fprintf(w, "\ntool calls (%d):\n", len(calls))
	for i, c := range calls {
		at := ""
		if c.At != nil {
			at = c.At.Local().Format("15:04:05") + " "
		}
		kind := ""
		switch {
		case c.Intercepted:
			kind = " [write, intercepted: dry run]"
		case c.Write:
			kind = " [write]"
		}
		args, _ := json.Marshal(c.Args)
		fmt.Fprintf(w, "  %d. %s%s%s %s\n", i+1, at, c.Tool, kind, args)
		out, label := c.Result, "→"
		if c.Error != "" {
			out, label = c.Error, "✗"
		}
		if out != "" {
			fmt.Fprintf(w, "     %s %s\n", label, strings.ReplaceAll(strings.TrimSpace(out), "\n", "\n       "))
		}
		if c.Truncated {
			fmt.Fprintf(w, "     [clipped: %d of %d bytes kept]\n", len(out), c.ResultSize)
		}
	}
}
