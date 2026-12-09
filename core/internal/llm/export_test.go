package llm

// What the external tests (live_test.go) use of the package's insides.
var (
	TextResult     = textResult
	OutcomeToolFor = outcomeTool
	Verdict        = verdict
)

// Reported is what the run's model reported.
func Reported(r *Result) any { return r.reported }
