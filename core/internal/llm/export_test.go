package llm

var (
	TextResult     = textResult
	OutcomeToolFor = outcomeTool
	Verdict        = verdict
)

func Reported(r *Result) any { return r.reported }
