package history

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const EventsCap = 256 << 10

type Entry struct {
	runstatus.Run
	Inputs        map[string]any        `json:"inputs,omitempty" desc:"Inputs it ran with (e.g. today, since): what the run covered."`
	Result        *llm.Result           `json:"result,omitempty" desc:"Result is the agent's result, for a prompt's runs that got as far as\nthe model."`
	Program       *programs.Execution   `json:"program,omitempty" desc:"Program is how a program's run went, for runs that got as far as\nstarting it."`
	Events        []occurrence.Observed `json:"events,omitempty" desc:"Events are what a run on events was for: the event (a batch: the\nevents) its stream printed, or the sample it was run with; a batch's\nnewest, up to EventsCap of them."`
	EventsNotKept int                   `json:"eventsNotKept,omitempty" desc:"EventsNotKept is how many of a batch's oldest events weren't kept, past EventsCap."`
}

type Summary struct {
	runstatus.Run
	ToolCalls int     `json:"toolCalls,omitempty"`
	CostUSD   float64 `json:"costUsd,omitempty" desc:"CostUSD is the run's cost at API list prices: runs on Anthropic's API only (a Claude\nplan's runs have no cost)."`
}

func newest(events []occurrence.Observed) ([]occurrence.Observed, int) {
	size := 0
	for i := len(events) - 1; i >= 0; i-- {
		b, _ := json.Marshal(events[i])
		if size += len(b); size > EventsCap && i < len(events)-1 {
			return events[i+1:], i + 1
		}
	}
	return events, 0
}

func (e *Entry) Qualify(of func(*string)) {
	of(&e.ID)
	of(&e.Hook)
	e.Folder = ""
}

func (e *Entry) Public() *Entry {
	public := &Entry{Run: e.Run}
	public.SessionID, public.Folder = "", ""
	if e.Result != nil {
		public.Result = &llm.Result{Text: e.Result.Text}
	}
	if p := e.Program; p != nil {
		public.Program = &programs.Execution{ExitCode: p.ExitCode, Summary: p.Summary}
	}
	return public
}

func (e *Entry) WriteText(w io.Writer) {
	line := func(format string, a ...any) { fmt.Fprintf(w, format+"\n", a...) }
	field := func(name, value string) {
		if value != "" {
			line("%s: %s", name, value)
		}
	}
	line("%s: %s", e.ID, e.Outcome)
	field("reason", e.Reason)
	field("origin", e.Origin)
	field("for", e.Occurrence)
	field("started", when(&e.StartedAt))
	field("finished", when(e.FinishedAt))
	field("backend", e.Backend)
	field("session", e.SessionID)
	field("folder", e.Folder)
	for _, k := range slices.Sorted(maps.Keys(e.Inputs)) {
		field("input "+k, compact(e.Inputs[k]))
	}
	if len(e.Events) > 0 {
		line("\nevents (%d):", len(e.Events))
		if e.EventsNotKept > 0 {
			line("  (the oldest %d not kept)", e.EventsNotKept)
		}
		for _, ev := range e.Events {
			line("  %s:%s %s at %s %s", ev.Stream, ev.ID, ev.Type, when(&ev.At), compact(ev.Data))
		}
	}
	if r := e.Result; r != nil {
		line("\n%s", r.Summary())
		field("outcome", strings.TrimSpace(r.Outcome+" "+r.Case))
		field("evidence", r.Evidence)
		if r.Output != nil {
			field("output", compact(r.Output))
		}
		line("\ntool calls (%d):", r.CallsNotKept+len(r.Calls))
		if r.CallsNotKept > 0 {
			line("  (the first %d not kept)", r.CallsNotKept)
		}
		for i, c := range r.Calls {
			writeCall(w, r.CallsNotKept+i+1, c)
		}
		line("\n%s", r.Text)
	}
	if p := e.Program; p != nil {
		line("\nexit code %d", p.ExitCode)
		field("summary", p.Summary)
		field("checksum", p.Checksum)
		field("notified", strings.Join(p.Notified, "; "))
		field("notify problems", strings.Join(p.NotifyProblems, "; "))
		field("clipped", p.Clipped)
		line("\n%s", p.Output)
	}
}

func writeCall(w io.Writer, n int, c llm.Call) {
	marks := ""
	if c.Write {
		marks += " [write]"
	}
	if c.Intercepted {
		marks += " [intercepted]"
	}
	args := compact(c.Args)
	if c.ArgsSize > 0 {
		args = fmt.Sprintf("[%d bytes of arguments not kept]", c.ArgsSize)
	}
	fmt.Fprintf(w, "  %d. %s%s %s\n", n, c.Tool, marks, args)
	result := "→ " + c.Result
	if c.Error != "" {
		result = "✗ " + c.Error
	}
	if c.Truncated {
		result += fmt.Sprintf(" [clipped: %d of %d bytes kept]", len(c.Result+c.Error), c.ResultSize)
	}
	fmt.Fprintf(w, "     %s\n", result)
}

func when(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Local().Format("Mon 2 Jan 2006 15:04:05")
}

func compact(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}
