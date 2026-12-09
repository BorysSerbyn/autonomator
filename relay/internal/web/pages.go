package web

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
	pwa "github.com/BorysSerbyn/autonomator/relay/web"
)

// Core is a core as its pages show it: its own health, never rolled up with another's.
type Core struct {
	Name  string
	State string
	// Health is ok, attention, error or none (the core's own), offline or incompatible.
	Health   string
	Summary  string
	Problem  string
	LastSeen *time.Time
	// About is its OS and app.
	About   string
	Reasons []Reason
	// Hint says what the relay can't do about its reasons.
	Hint string
	// Running is whether one of its routines or hooks runs now.
	Running bool
}

// Away is whether the relay can't read it: it's offline or incompatible.
func (c Core) Away() bool { return c.State != session.Connected }

// Reason is why a core's health is error or attention, linking to what it's about.
type Reason struct {
	Text, Health, Href string
}

// Row is a routine or a hook.
type Row struct {
	Name, Href string
	// Kind is Prompt or Program.
	Kind string
	// When is its schedule, the event it runs on, or Paused.
	When      string
	Health    string
	Summary   string
	NextRunAt *time.Time
	LastRun   *wire.LastRun
	Running   bool
}

// dot is a health dot, pulsing while what it's for runs.
type dot struct {
	Health  string
	Running bool
}

type link struct{ Href, Text string }

type section struct {
	Title string
	Rows  []Row
}

type fact struct{ Label, Value string }

type page struct {
	Title    string
	SignIn   bool
	Back     *link
	Name     string
	Error    string
	Core     Core
	Cores    []Core
	Sections []section
	Row      Row
	Facts    []fact
	Runs     []wire.Run
	Run      wire.RunDetail
	Output   string
	// Update is a newer relay's version, when one is released.
	Update string
}

var healthWords = map[string]string{"ok": "OK", "attention": "Attention", "error": "Error", "none": "Not running"}

// dotLabels are what a health dot says to a screen reader.
var dotLabels = map[string]string{"ok": "OK", "attention": "Needs attention", "error": "Error", "none": "Not running",
	"offline": "Offline", "incompatible": "Incompatible", "stale": "Last known"}

func dotLabel(health string) string { return cmp.Or(dotLabels[health], health) }

func oneLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(s)
}

func rowHref(core, name string, hook bool) string {
	if hook {
		return "/cores/" + core + "/hooks/" + name
	}
	return "/cores/" + core + "/routines/" + name
}

func view(c keeper.Core) Core {
	v := Core{Name: c.Name, State: c.State, Problem: session.Brief(oneLine(c.Problem)), LastSeen: c.LastSeen}
	alive := false
	if h := c.Hello; h != nil {
		os := cmp.Or(map[string]string{"linux": "Linux", "darwin": "macOS"}[h.OS], h.OS)
		v.About, alive = os+" · "+h.App+" "+h.Version, h.SchedulerAlive
	}
	if st := c.Status; st != nil {
		v.Health, v.Summary, v.Running = st.Health, oneLine(st.Summary), st.Busy
		for _, r := range st.Reasons {
			v.Reasons = append(v.Reasons, reason(c.Name, r))
			if r.Acknowledge || r.Gaps {
				v.Hint = "Acknowledge, catch up or dismiss from a desktop app: the relay only shows."
			}
		}
	}
	if v.Summary == "" && len(v.Reasons) > 0 {
		v.Summary = v.Reasons[0].Text
	}
	v.Summary = cmp.Or(v.Summary, healthWords[v.Health])
	switch {
	case c.State == session.Unreachable:
		v.Health, v.Summary = "offline", "Offline"
	case c.State == session.Incompatible:
		v.Health, v.Summary = "incompatible", "Incompatible"
	case !alive:
		v.Health, v.Summary = "error", "Its scheduler isn't running"
	case c.Status == nil:
		v.Health, v.Summary = "none", "Connecting"
	}
	v.Running = v.Running && !v.Away() && alive
	if v.Away() {
		for i := range v.Reasons {
			v.Reasons[i].Health = "stale" // as last known
		}
	}
	return v
}

func reason(core string, r wire.Reason) Reason {
	v := Reason{Text: oneLine(r.Text), Health: "none"}
	switch {
	case r.Failed:
		v.Health = "error"
	case r.Acknowledge || r.Gaps:
		v.Health = "attention"
	}
	switch {
	case r.Run != "":
		v.Href = "/cores/" + core + "/runs/" + r.Run
	case r.Routine != "":
		v.Href = rowHref(core, r.Routine, r.Hook)
	}
	return v
}

func kind(k string) string {
	if k == "program" {
		return "Program"
	}
	return "Prompt"
}

// rows are a core's kept routines and hooks, each merged with its status.
func rows(c keeper.Core) (routines, hooks []Row) {
	for _, r := range c.Routines {
		routines = append(routines, Row{Name: r.Name, Kind: kind(r.Kind), When: cmp.Or(r.ScheduleText, "By hand")})
	}
	for _, h := range c.Hooks {
		hooks = append(hooks, Row{Name: h.Name, Kind: kind(h.Kind), When: "On " + cmp.Or(h.On.Label, h.On.Type, h.On.Watcher+" events")})
	}
	var st wire.Status
	if c.Status != nil {
		st = *c.Status
	}
	routines, hooks = merge(c.Name, routines, st.Routines, false), merge(c.Name, hooks, st.Hooks, true)
	if c.State != session.Connected {
		// As last known: no live health, and no next run as if it were current.
		for _, list := range [][]Row{routines, hooks} {
			for i := range list {
				list[i].Health, list[i].Summary, list[i].NextRunAt, list[i].Running = "stale", "Last known", nil, false
			}
		}
	}
	return routines, hooks
}

func merge(core string, rows []Row, statuses []wire.RowStatus, hook bool) []Row {
	for _, st := range statuses {
		i := slices.IndexFunc(rows, func(r Row) bool { return r.Name == st.Name })
		if i < 0 {
			i, rows = len(rows), append(rows, Row{Name: st.Name, Kind: kind("")})
		}
		row := &rows[i]
		row.Health, row.Summary, row.NextRunAt, row.LastRun, row.Running = st.Health, oneLine(st.Summary), st.NextRunAt, st.LastRun, st.Running
		if !st.Enabled {
			row.When = "Paused"
		}
	}
	for i := range rows {
		rows[i].Href = rowHref(core, rows[i].Name, hook)
		rows[i].Health = cmp.Or(rows[i].Health, "none")
		rows[i].Summary = cmp.Or(rows[i].Summary, healthWords[rows[i].Health])
	}
	return rows
}

func facts(pairs ...string) []fact {
	var list []fact
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			list = append(list, fact{pairs[i], pairs[i+1]})
		}
	}
	return list
}

func timeOf(v any) (time.Time, bool) {
	switch t := v.(type) {
	case time.Time:
		return t.Local(), !t.IsZero()
	case *time.Time:
		if t != nil {
			return t.Local(), !t.IsZero()
		}
	}
	return time.Time{}, false
}

// short is a time in a list: the time today, the day this week, the date before.
func short(v any) string {
	t, ok := timeOf(v)
	if !ok {
		return ""
	}
	now := time.Now()
	switch {
	case t.YearDay() == now.YearDay() && t.Year() == now.Year():
		return t.Format("15:04")
	case now.Sub(t) < 6*24*time.Hour && t.Before(now):
		return t.Format("Mon 15:04")
	case t.Year() == now.Year():
		return t.Format("2 Jan")
	}
	return t.Format("2 Jan 2006")
}

func long(v any) string {
	t, ok := timeOf(v)
	if !ok {
		return ""
	}
	if t.Year() != time.Now().Year() {
		return t.Format("Mon 2 Jan 2006 15:04:05")
	}
	return t.Format("Mon 2 Jan 15:04:05")
}

func ago(v any) string {
	t, ok := timeOf(v)
	switch d := time.Since(t); {
	case !ok:
		return ""
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return "on " + t.Format("2 Jan")
}

func took(from, to any) string {
	a, ok := timeOf(from)
	b, ok2 := timeOf(to)
	switch d := b.Sub(a).Round(time.Second); {
	case !ok || !ok2 || d <= 0:
		return ""
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	default:
		return fmt.Sprintf("%d h %d min", int(d.Hours()), int(d.Minutes())%60)
	}
}

func outcomeTint(outcome string) string {
	switch outcome {
	case "success":
		return "green"
	case "failed", "needs-reauth":
		return "red"
	case "running", "queued":
		return "blue"
	case "missed":
		return "yellow"
	}
	return ""
}

var templates = func() map[string]*template.Template {
	funcs := template.FuncMap{"short": short, "ago": ago, "took": took, "outcomeTint": outcomeTint, "dotLabel": dotLabel,
		"dot":   func(health string, running bool) dot { return dot{health, running} },
		"asset": func(path string) string { return "/static/" + path + "?v=" + pwa.Version }}
	m := map[string]*template.Template{}
	for _, name := range []string{"signin", "cores", "core", "runs", "run", "problem"} {
		m[name] = template.Must(template.New("").Funcs(funcs).ParseFS(pwa.Templates, "layout.html", name+".html"))
	}
	return m
}()

func render(w http.ResponseWriter, status int, name string, p page) {
	var b bytes.Buffer
	if err := templates[name].ExecuteTemplate(&b, "page", p); err != nil {
		log.Printf("page %s: %v", name, err)
		http.Error(w, "the page failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(b.Bytes())
}

func notFound(w http.ResponseWriter, what string) {
	render(w, http.StatusNotFound, "problem", page{Title: "Not found", Error: "No such " + what + ".", Back: &link{"/", "Cores"}})
}

func (s *Server) cores(w http.ResponseWriter, _ *http.Request) {
	p := page{Title: "Cores", Update: s.Updates.Available()}
	for _, c := range s.Cores.Cores() {
		p.Cores = append(p.Cores, view(c))
	}
	render(w, http.StatusOK, "cores", p)
}

func (s *Server) core(w http.ResponseWriter, r *http.Request) {
	c, ok := s.Cores.Core(r.PathValue("name"))
	if !ok {
		notFound(w, "core")
		return
	}
	routines, hooks := rows(c)
	render(w, http.StatusOK, "core", page{Title: c.Name, Back: &link{"/", "Cores"}, Core: view(c),
		Sections: []section{{"Routines", routines}, {"Hooks", hooks}}})
}

const askTimeout = 20 * time.Second

// ask asks a core, answering the status to show when it fails.
func (s *Server) ask(r *http.Request, command string, args map[string]any, out any) (int, error) {
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	err := s.Cores.Ask(ctx, r.PathValue("name"), command, args, out)
	switch {
	case err == nil:
		return http.StatusOK, nil
	case errors.Is(err, keeper.ErrNoCore):
		return http.StatusNotFound, errors.New("no such core")
	case errors.Is(err, session.ErrUnreachable):
		return http.StatusServiceUnavailable, errors.New("the core can't be reached")
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusServiceUnavailable, errors.New("the core didn't answer in time")
	case strings.Contains(err.Error(), "no such "):
		return http.StatusNotFound, err
	}
	return http.StatusBadGateway, err
}

// runs shows a routine's or a hook's latest runs, asked of the core now.
func (s *Server) runs(hook bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := s.Cores.Core(r.PathValue("name"))
		if !ok {
			notFound(w, "core")
			return
		}
		routines, hooks := rows(c)
		list, what, label := routines, "routine", "Schedule"
		if hook {
			list, what, label = hooks, "hook", "Runs"
		}
		i := slices.IndexFunc(list, func(row Row) bool { return row.Name == r.PathValue("row") })
		if i < 0 {
			notFound(w, what)
			return
		}
		row := list[i]
		p := page{Title: row.Name, Back: &link{"/cores/" + c.Name, c.Name}, Core: view(c), Row: row,
			Facts: facts(label, row.When, "Next run", long(row.NextRunAt))}
		var got wire.Runs
		if _, err := s.ask(r, "runs", map[string]any{"routine": row.Name, "limit": 20}, &got); err != nil {
			p.Error = err.Error()
		}
		p.Runs = slices.DeleteFunc(got.Runs, func(run wire.Run) bool { return run.Hook != hook })
		render(w, http.StatusOK, "runs", p)
	}
}

func (s *Server) run(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var run wire.RunDetail
	if status, err := s.ask(r, "runs show", map[string]any{"id": r.PathValue("id")}, &run); err != nil {
		render(w, status, "problem", page{Title: "No run", Error: err.Error(), Back: &link{"/cores/" + name, name}})
		return
	}
	c, _ := s.Cores.Core(name)
	p := page{Title: run.Routine, Back: &link{rowHref(name, run.Routine, run.Hook), run.Routine}, Core: view(c), Run: run,
		Facts: facts("Scheduled", long(run.For), "Started", long(run.StartedAt), "Finished", long(run.FinishedAt), "Took", took(run.StartedAt, run.FinishedAt))}
	if run.Result != nil {
		p.Output = run.Result.Text
	}
	if run.Program != nil {
		p.Facts = append(p.Facts, fact{"Exit code", fmt.Sprint(run.Program.ExitCode)})
		p.Output = run.Program.Summary
	}
	if strings.TrimSpace(p.Output) == strings.TrimSpace(run.Reason) {
		p.Output = ""
	}
	render(w, http.StatusOK, "run", p)
}
