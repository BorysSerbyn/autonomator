package llm

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	OutcomeDone        = "done"
	OutcomeNothingToDo = "nothing_to_do"
	OutcomeFailed      = "failed"
)

const OutcomeTool = "report_outcome"

type Contract struct {
	Done        string   `json:"done,omitempty"`
	NothingToDo []string `json:"nothingToDo,omitempty"`
	Writes      []string `json:"writes,omitempty"`
}

func (c Contract) Declared() bool { return c.Done != "" }

func (c Contract) outcomes() []string {
	if len(c.NothingToDo) == 0 {
		return []string{OutcomeDone, OutcomeFailed}
	}
	return []string{OutcomeDone, OutcomeNothingToDo, OutcomeFailed}
}

func (c Contract) Instructions() string {
	if !c.Declared() {
		return "When you're finished, call " + OutcomeTool + ` once: "done" if you did what the prompt asks, ` +
			`"failed" if you couldn't (a tool refused or errored, or its results look wrong or incomplete). Give the reason.`
	}
	var b strings.Builder
	b.WriteString("When you're finished, call " + OutcomeTool + " once:\n")
	fmt.Fprintf(&b, "- done: %s", strings.TrimSpace(c.Done))
	if len(c.Writes) > 0 {
		fmt.Fprintf(&b, " (needs a successful %s)", strings.Join(c.Writes, " and "))
	}
	switch len(c.NothingToDo) {
	case 0:
		b.WriteString("\n- nothing_to_do: never")
	case 1:
		fmt.Fprintf(&b, "\n- nothing_to_do: only if %s (give it as case)", c.NothingToDo[0])
	default:
		fmt.Fprintf(&b, "\n- nothing_to_do: only if one of these, given as case: %s", strings.Join(c.NothingToDo, "; "))
	}
	b.WriteString("\n- failed: anything else, including tool results that look wrong, stale or incomplete. When unsure, failed.")
	return b.String()
}

const contextToAskIn = 16_000

type sized interface{ ContextSize() (tokens int) }

func AsksOutcome(model any) bool {
	s, ok := model.(sized)
	return !ok || s.ContextSize() <= 0 || s.ContextSize() >= contextToAskIn
}

const notAsked = "its model's context is too small to ask it how the run went"

func unasked(res *Result, c Contract, section string, cutOff bool) error {
	if err := toolsFailed(res); err != nil {
		return err
	}
	the := said.T("the ", said.NounOf(section))
	missing := res.missingWrites(c.Writes)
	switch {
	case cutOff:
		return &RunFailedError{Says: said.T(the, "'s answer was cut off: its model ran out of room")}
	case len(missing) > 0:
		return &RunFailedError{Says: said.T(the, " ended, but "+strings.Join(missing, " and ")+" never succeeded (its outcome contract needs it)")}
	case res.Output == nil && strings.TrimSpace(res.Text) == "" && len(res.succeeded) == 0:
		return &RunFailedError{Says: said.T(the, " ended with no answer, and no tool it called worked")}
	}
	res.Outcome, res.Reason = OutcomeDone, notAsked
	return nil
}

type reported struct {
	outcome, reason string
	kase, evidence  string
}

func outcomeTool(res *Result, c Contract) Tool {
	props := map[string]any{
		"outcome":  map[string]any{"type": "string", "enum": c.outcomes()},
		"reason":   map[string]any{"type": "string", "description": "Why, in one sentence."},
		"evidence": map[string]any{"type": "string", "description": "Optional, short: what shows it (e.g. the message posted)."},
	}
	if len(c.NothingToDo) > 0 {
		props["case"] = map[string]any{"type": "string", "enum": c.NothingToDo,
			"description": "For nothing_to_do: which case."}
	}
	return Tool{
		Name:        OutcomeTool,
		Description: "Report how this run went. Call once, at the end.",
		InputSchema: map[string]any{"type": "object", "properties": props, "required": []string{"outcome", "reason"}},
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		Call: func(_ context.Context, args map[string]any) (*sdk.CallToolResult, error) {
			rep := &reported{}
			rep.outcome, _ = args["outcome"].(string)
			rep.reason, _ = args["reason"].(string)
			rep.kase, _ = args["case"].(string)
			rep.evidence, _ = args["evidence"].(string)
			call := res.startCall(OutcomeTool, "", args, false)
			if msg := refusal(res, c, rep); msg != "" {
				res.endCall(call, callEnd{err: msg})
				return textResult(msg, true), nil
			}
			res.report(rep)
			res.endCall(call, callEnd{result: "Recorded."})
			return textResult("Recorded.", false), nil
		},
	}
}

func refusal(res *Result, c Contract, r *reported) string {
	switch r.outcome {
	case OutcomeDone:
		if missing := res.missingWrites(c.Writes); len(missing) > 0 {
			return fmt.Sprintf("done needs a successful call of %s, and this run has none: if it couldn't be done, report failed and say why",
				strings.Join(missing, " and "))
		}
	case OutcomeNothingToDo:
		if len(c.NothingToDo) == 0 {
			return "this prompt declares no nothing-to-do cases: report done or failed"
		}
		if !slices.Contains(c.NothingToDo, r.kase) {
			return fmt.Sprintf("nothing_to_do must give one of the prompt's cases as case: %q. If none applies, report failed", c.NothingToDo)
		}
	case OutcomeFailed:
	default:
		return "outcome must be " + strings.Join(c.outcomes(), ", ")
	}
	return ""
}

type RunFailedError struct {
	Reason string
	Says   said.Text
}

func (e *RunFailedError) Error() string {
	if !e.Says.IsZero() {
		return e.Says.String()
	}
	return e.Reason
}

func (e *RunFailedError) Unwrap() error {
	if e.Says.IsZero() {
		return nil
	}
	return &said.Error{Text: e.Says}
}

func toolsFailed(res *Result) error {
	if res.reauth != nil {
		return res.reauth
	}
	for _, w := range res.lastWrites {
		if w.err != "" {
			return &RunFailedError{Reason: fmt.Sprintf("%s failed: %s", w.tool, w.err)}
		}
	}
	return nil
}

func verdict(res *Result, c Contract, section string) error {
	if err := toolsFailed(res); err != nil {
		return err
	}
	r := res.reported
	if r == nil && res.Output != nil {
		r = &reported{outcome: OutcomeDone}
		res.reported = r
	}
	switch {
	case r == nil:
		return &RunFailedError{Says: said.T("the ", said.NounOf(section), " ended without reporting an outcome")}
	case r.outcome == OutcomeFailed:
		return &RunFailedError{Says: said.T("the ", said.NounOf(section), " reported it failed: "+r.reason)}
	case r.outcome == OutcomeNothingToDo && len(c.NothingToDo) == 0:
		return &RunFailedError{Says: said.T("the ", said.NounOf(section), " reported nothing to do, but declares no nothing-to-do cases: "+r.reason)}
	case r.outcome == OutcomeNothingToDo && !slices.Contains(c.NothingToDo, r.kase):
		return &RunFailedError{Says: said.T("the ", said.NounOf(section), " reported nothing to do without citing one of its cases: "+r.reason)}
	case r.outcome == OutcomeDone:
		if missing := res.missingWrites(c.Writes); len(missing) > 0 {
			return &RunFailedError{Says: said.F("the %s reported done, but %s never succeeded (its outcome contract needs it): %s", said.NounOf(section), strings.Join(missing, " and "), r.reason)}
		}
	}
	res.Outcome, res.Reason, res.Case, res.Evidence = r.outcome, r.reason, r.kase, r.evidence
	return nil
}

func (r *Result) missingWrites(writes []string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var missing []string
	for _, w := range writes {
		if !slices.Contains(r.succeeded, w) {
			missing = append(missing, w)
		}
	}
	return missing
}
