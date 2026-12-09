package cli

type LogsOutput struct {
	Path  string    `json:"path"`
	Name  string    `json:"name"`
	Hook  bool      `json:"hook,omitempty"`
	Runs  []string  `json:"runs"`
	Files []LogFile `json:"files"`
}

type LogFile struct {
	Name  string `json:"name"`
	Bytes int    `json:"bytes"`
}

type ReportOutput struct {
	Repo   string      `json:"repo"`
	URL    string      `json:"url"`
	Title  string      `json:"title"`
	Body   string      `json:"body"`
	Logs   *LogsOutput `json:"logs,omitempty"`
	Opened bool        `json:"opened"`
}

func group(hook bool) string {
	if hook {
		return "hooks"
	}
	return "routines"
}

func (c CLI) ExportLogs(name string, hook bool) (LogsOutput, error) {
	var out LogsOutput
	return out, c.call(&out, group(hook), "logs", name)
}

func (c CLI) ReportBug(name string, hook bool, title, description string, includeLogs bool) (ReportOutput, error) {
	args := []string{group(hook), "report", name, "--title=" + title, "--description=" + description}
	if includeLogs {
		args = append(args, "--include-logs")
	}
	var out ReportOutput
	return out, c.call(&out, args...)
}
