package history

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (e *Entry) WriteText(w io.Writer) {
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
