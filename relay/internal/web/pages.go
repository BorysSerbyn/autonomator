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

	"github.com/BorysSerbyn/autonomator/core/serve"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
	pwa "github.com/BorysSerbyn/autonomator/relay/web"
)

type Core struct {
	Name     string
	State    string
	Health   string
	Summary  string
	Problem  string
	LastSeen *time.Time
	About    string
	Reasons  []Reason
	Hint     string
	Running  bool
}

func (c Core) Away() bool { return c.State != serve.Connected }

type Reason struct {
	Text, Health, Href string
}

type Row struct {
	Name, Href string
	Shown      string
	Called     string
	Label      string
	When       string
	Health     string
	Summary    string
	NextRunAt  *time.Time
	LastRun    *wire.RunStatusRun
	Running    bool
}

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
	Runs     []wire.RunSummary
	Run      wire.RunRecord
	Output   string
	Update   updateView
	Said     string
	Push     pushView
	Notify   bool
}

type updateView struct {
	Version, Problem string
	Auto             bool
}

var healthWords = map[string]string{"ok": "OK", "attention": "Attention", "error": "Error", "none": "Not running"}

var dotLabels = map[string]string{"ok": "OK", "attention": "Needs attention", "error": "Error", "none": "Not running",
	"offline": "Offline", "incompatible": "Incompatible", "stale": "Last known"}

func dotLabel(health string) string { return cmp.Or(dotLabels[health], health) }

func oneLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(s)
}

func rowHref(core, name string) string {
	return "/cores/" + core + "/automations/" + name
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
			if r.Action == "show-notifications" || r.Gaps {
				v.Hint = "Acknowledge, catch up or dismiss from a desktop app: the relay only shows."
			}
		}
	}
	if v.Summary == "" && len(v.Reasons) > 0 {
		v.Summary = v.Reasons[0].Text
	}
	v.Summary = cmp.Or(v.Summary, healthWords[v.Health])
	switch {
	case c.State == serve.Unreachable:
		v.Health, v.Summary = "offline", "Offline"
	case c.State == serve.Incompatible:
		v.Health, v.Summary = "incompatible", "Incompatible"
	case !alive:
		v.Health, v.Summary = "error", "Its scheduler isn't running"
	case c.Status == nil:
		v.Health, v.Summary = "none", "Connecting"
	}
	v.Running = v.Running && !v.Away() && alive
	if v.Away() {
		for i := range v.Reasons {
			v.Reasons[i].Health = "stale"
		}
	}
	return v
}

func reason(core string, r wire.RunStatusReason) Reason {
	v := Reason{Text: oneLine(r.Text), Health: cmp.Or(r.Health, "none")}
	switch {
	case r.Action == "show-run" && r.Run != "":
		v.Href = "/cores/" + core + "/runs/" + r.Run
	case r.Action == "show-run" && r.Hook != "":
		v.Href = rowHref(core, r.Hook)
	}
	return v
}

func rows(c keeper.Core) []Row {
	var list []Row
	for _, r := range c.Hooks {
		row := Row{Name: r.Name, Href: rowHref(c.Name, r.Name), Shown: r.SectionTitle, Called: capitalized(r.Called), When: r.When,
			Health: cmp.Or(r.Health, "none"), Summary: cmp.Or(oneLine(r.Summary), healthWords[r.Health]), NextRunAt: r.NextRunAt,
			LastRun: r.LastRun, Running: r.Running}
		if len(r.Facts) > 0 {
			row.Label = r.Facts[0].Label
		}
		if !r.Enabled && r.Summary != "" {
			row.When = oneLine(r.Summary)
		}
		if c.State != serve.Connected {
			row.Health, row.Summary, row.NextRunAt, row.Running = "stale", "Last known", nil, false
		}
		list = append(list, row)
	}
	return list
}

func capitalized(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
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

var tints = map[string]string{"ok": "green", "attention": "yellow", "error": "red"}

func tint(health string) string { return tints[health] }

var templates = func() map[string]*template.Template {
	funcs := template.FuncMap{"short": short, "ago": ago, "took": took, "tint": tint, "dotLabel": dotLabel,
		"dot":   func(health string, running bool) dot { return dot{health, running} },
		"asset": func(path string) string { return "/static/" + path + "?v=" + pwa.Version }}
	m := map[string]*template.Template{}
	for _, name := range []string{"signin", "cores", "core", "runs", "run", "problem", "notifications"} {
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
	p := page{Title: "Cores", Update: updateView{Version: s.Updates.Available(), Problem: s.Updates.Problem(), Auto: s.Updates.Automatic()}, Notify: s.Push != nil}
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
	render(w, http.StatusOK, "core", page{Title: c.Name, Back: &link{"/", "Cores"}, Core: view(c),
		Sections: []section{{"Automations", rows(c)}}})
}

const askTimeout = 20 * time.Second

func (s *Server) ask(r *http.Request, command string, args map[string]any, out any) (int, error) {
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	err := s.Cores.Ask(ctx, r.PathValue("name"), command, args, out)
	switch {
	case err == nil:
		return http.StatusOK, nil
	case errors.Is(err, keeper.ErrNoCore):
		return http.StatusNotFound, errors.New("no such core")
	case errors.Is(err, serve.ErrUnreachable):
		return http.StatusServiceUnavailable, errors.New("the core can't be reached")
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusServiceUnavailable, errors.New("the core didn't answer in time")
	case strings.Contains(err.Error(), "no such "):
		return http.StatusNotFound, err
	}
	return http.StatusBadGateway, err
}

func (s *Server) runs() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := s.Cores.Core(r.PathValue("name"))
		if !ok {
			notFound(w, "core")
			return
		}
		list := rows(c)
		i := slices.IndexFunc(list, func(row Row) bool { return row.Name == r.PathValue("row") })
		if i < 0 {
			notFound(w, "automation")
			return
		}
		row := list[i]
		p := page{Title: row.Name, Back: &link{"/cores/" + c.Name, c.Name}, Core: view(c), Row: row,
			Facts: facts(row.Label, row.When, "Next run", long(row.NextRunAt))}
		var got wire.RunsPage
		if _, err := s.ask(r, "runs", map[string]any{"routine": row.Name, "limit": 20}, &got); err != nil {
			p.Error = err.Error()
		}
		p.Runs = got.Runs
		render(w, http.StatusOK, "runs", p)
	}
}

func (s *Server) run(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var run wire.RunRecord
	if status, err := s.ask(r, "runs show", map[string]any{"id": r.PathValue("id")}, &run); err != nil {
		render(w, status, "problem", page{Title: "No run", Error: err.Error(), Back: &link{"/cores/" + name, name}})
		return
	}
	c, _ := s.Cores.Core(name)
	p := page{Title: run.Hook, Back: &link{rowHref(name, run.Hook), run.Hook}, Core: view(c), Run: run,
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
