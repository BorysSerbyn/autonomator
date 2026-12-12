package cli

import "github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"

func group(hook bool) string {
	if hook {
		return "hooks"
	}
	return "routines"
}

func (c CLI) ExportLogs(name string, hook bool) (contract.LogsOutput, error) {
	var out contract.LogsOutput
	return out, c.call(&out, group(hook), "logs", name)
}

func (c CLI) ReportBug(name string, hook bool, title, description string, includeLogs bool) (contract.ReportOutput, error) {
	args := []string{group(hook), "report", name, "--title=" + title, "--description=" + description}
	if includeLogs {
		args = append(args, "--include-logs")
	}
	var out contract.ReportOutput
	return out, c.call(&out, args...)
}
