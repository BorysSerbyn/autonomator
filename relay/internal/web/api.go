package web

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

// Core is a core as the API shows it: its own health, never rolled up with another's.
type Core struct {
	Name string `json:"name"`
	// State is connected, unreachable or incompatible.
	State string `json:"state"`
	// Health is ok, attention, error or none (the core's own), offline or incompatible.
	Health         string        `json:"health"`
	Summary        string        `json:"summary"`
	Problem        string        `json:"problem,omitempty"`
	Since          time.Time     `json:"since"`
	LastSeen       *time.Time    `json:"lastSeen,omitempty"`
	App            string        `json:"app,omitempty"`
	Version        string        `json:"version,omitempty"`
	OS             string        `json:"os,omitempty"`
	SchedulerAlive bool          `json:"schedulerAlive"`
	Busy           bool          `json:"busy"`
	Reasons        []wire.Reason `json:"reasons"`
}

// Row is a routine or a hook.
type Row struct {
	Name         string        `json:"name"`
	Kind         string        `json:"kind,omitempty"`
	Description  string        `json:"description,omitempty"`
	Enabled      bool          `json:"enabled"`
	ScheduleText string        `json:"scheduleText,omitempty"`
	On           *wire.On      `json:"on,omitempty"`
	Health       string        `json:"health,omitempty"`
	Summary      string        `json:"summary,omitempty"`
	Problem      string        `json:"problem,omitempty"`
	NextRunAt    *time.Time    `json:"nextRunAt,omitempty"`
	LastRun      *wire.LastRun `json:"lastRun,omitempty"`
	Gaps         int           `json:"gaps,omitempty"`
}

func oneLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(s)
}

func view(c keeper.Core) Core {
	v := Core{Name: c.Name, State: c.State, Problem: c.Problem, Since: c.Since, LastSeen: c.LastSeen, Reasons: []wire.Reason{}}
	if h := c.Hello; h != nil {
		v.App, v.Version, v.OS, v.SchedulerAlive = h.App, h.Version, h.OS, h.SchedulerAlive
	}
	if st := c.Status; st != nil {
		v.Health, v.Summary, v.Busy = st.Health, oneLine(st.Summary), st.Busy
		for _, r := range st.Reasons {
			r.Text = oneLine(r.Text)
			v.Reasons = append(v.Reasons, r)
		}
	}
	switch {
	case c.State == session.Unreachable:
		v.Health, v.Summary, v.Busy = "offline", "Offline", false
	case c.State == session.Incompatible:
		v.Health, v.Summary, v.Busy = "incompatible", "Incompatible", false
	case !v.SchedulerAlive:
		v.Health, v.Summary = "error", "Its scheduler isn't running"
	case c.Status == nil:
		v.Health, v.Summary = "none", "Connecting"
	}
	return v
}

func (s *Server) cores(w http.ResponseWriter, _ *http.Request) {
	list := []Core{}
	for _, c := range s.Cores.Cores() {
		list = append(list, view(c))
	}
	writeJSON(w, http.StatusOK, list)
}

func merge(rows []Row, statuses []wire.RowStatus) []Row {
	for _, st := range statuses {
		i := slices.IndexFunc(rows, func(r Row) bool { return r.Name == st.Name })
		if i < 0 {
			i, rows = len(rows), append(rows, Row{Name: st.Name})
		}
		row := &rows[i]
		row.Enabled, row.Health, row.Summary, row.Problem = st.Enabled, st.Health, oneLine(st.Summary), st.Problem
		row.NextRunAt, row.LastRun, row.Gaps = st.NextRunAt, st.LastRun, st.Gaps
	}
	return rows
}

// rows answers a core's routines or hooks: its kept rows, each merged with
// its status.
func (s *Server) rows(w http.ResponseWriter, r *http.Request, list func(keeper.Core) []Row, statuses func(*wire.Status) []wire.RowStatus) {
	c, ok := s.Cores.Core(r.PathValue("name"))
	if !ok {
		writeJSON(w, http.StatusNotFound, problem{"no such core"})
		return
	}
	var st []wire.RowStatus
	if c.Status != nil {
		st = statuses(c.Status)
	}
	writeJSON(w, http.StatusOK, merge(list(c), st))
}

func (s *Server) routines(w http.ResponseWriter, r *http.Request) {
	s.rows(w, r, func(c keeper.Core) []Row {
		rows := []Row{}
		for _, rt := range c.Routines {
			rows = append(rows, Row{Name: rt.Name, Kind: rt.Kind, Description: rt.Description, Enabled: rt.Enabled, ScheduleText: rt.ScheduleText})
		}
		return rows
	}, func(st *wire.Status) []wire.RowStatus { return st.Routines })
}

func (s *Server) hooks(w http.ResponseWriter, r *http.Request) {
	s.rows(w, r, func(c keeper.Core) []Row {
		rows := []Row{}
		for _, h := range c.Hooks {
			rows = append(rows, Row{Name: h.Name, Kind: h.Kind, Description: h.Description, Enabled: h.Enabled, On: &h.On})
		}
		return rows
	}, func(st *wire.Status) []wire.RowStatus { return st.Hooks })
}

const askTimeout = 20 * time.Second

func (s *Server) ask(w http.ResponseWriter, r *http.Request, command string, args map[string]any, out any) bool {
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	err := s.Cores.Ask(ctx, r.PathValue("name"), command, args, out)
	switch {
	case err == nil:
		return true
	case errors.Is(err, keeper.ErrNoCore):
		writeJSON(w, http.StatusNotFound, problem{"no such core"})
	case errors.Is(err, session.ErrUnreachable), errors.Is(err, context.DeadlineExceeded):
		writeJSON(w, http.StatusServiceUnavailable, problem{"the core can't be reached: " + err.Error()})
	default:
		writeJSON(w, http.StatusBadGateway, problem{err.Error()})
	}
	return false
}

func (s *Server) runs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit < 1 || limit > 100 {
		limit = 20
	}
	args := map[string]any{"limit": limit}
	for _, key := range []string{"routine", "before"} {
		if v := q.Get(key); v != "" {
			args[key] = v
		}
	}
	page := wire.Runs{Runs: []wire.Run{}}
	if s.ask(w, r, "runs", args, &page) {
		writeJSON(w, http.StatusOK, page)
	}
}

func (s *Server) run(w http.ResponseWriter, r *http.Request) {
	var run wire.RunDetail
	if s.ask(w, r, "runs show", map[string]any{"id": r.PathValue("id")}, &run) {
		writeJSON(w, http.StatusOK, run)
	}
}
