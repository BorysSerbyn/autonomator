package engine

import "slices"

type Action struct {
	Name    string   `json:"name" jsonschema:"enum=run,enum=dry-run,enum=stop,enum=review,enum=turn-on,enum=pause,enum=resume,enum=logs,enum=report,enum=fire,enum=fire-dry-run,enum=sign-in,enum=catch-up,enum=dismiss,enum=edit,enum=delete"`
	Command []string "json:\"command\" desc:\"Command takes it: the CLI's arguments after its executable, to run as\\nthey are (with --json, but sign-in, which asks in a browser: --browser),\\nplus what the action asks for: fire's --event-json, dismiss's occurrence\\nor --all, edit's --from, report's --title and --description.\""
}

type Actions []Action

func (as Actions) Has(name string) bool {
	return slices.ContainsFunc(as, func(a Action) bool { return a.Name == name })
}

func (as *Actions) add(name string, command ...string) {
	*as = append(*as, Action{Name: name, Command: command})
}

func (as *Actions) toggle(group, name string, turnOn, enabled, trusted bool, turnOnFlags ...string) {
	as.add("review", group, "trust", name, "--check")
	if turnOn {
		as.add("turn-on", append([]string{group, "trust", name, "--yes"}, turnOnFlags...)...)
	}
	switch {
	case enabled:
		as.add("pause", group, "pause", name)
	case trusted:
		as.add("resume", group, "resume", name)
	}
}
