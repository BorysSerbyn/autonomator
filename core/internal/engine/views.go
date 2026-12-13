package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type Actions []Action

func (as Actions) Has(name string) bool {
	return slices.ContainsFunc(as, func(a Action) bool { return a.Name == name })
}

func (as *Actions) add(name string, command ...string) *Action {
	*as = append(*as, Action{Name: name, Command: command})
	return &(*as)[len(*as)-1]
}

func (as *Actions) toggle(group, name string, turnOn, enabled, trusted bool, turnOnFlags ...string) {
	as.add("review", group, "trust", name, "--check")
	if turnOn {
		t := as.add("turn-on", append([]string{group, "trust", name, "--yes"}, turnOnFlags...)...)
		t.Review = !trusted
	}
	switch {
	case enabled:
		as.add("pause", group, "pause", name)
	case trusted:
		as.add("resume", group, "resume", name)
	}
}

func wontRun(rows []DependencyFacts) string {
	var labels []string
	for _, r := range rows {
		if r.Permission != nil && r.Permission.Blocks {
			labels = append(labels, r.Permission.Label)
		}
	}
	switch len(labels) {
	case 0:
		return ""
	case 1:
		return "It won't run until " + labels[0] + " is allowed."
	}
	return "It won't run until " + words.And(labels) + " are allowed."
}

type DependentRow struct {
	Name string `json:"name"`
	Off  bool   `json:"off,omitempty" desc:"Off is true when it holds this closed while it runs, rather than needing\nit running."`
}

type ExternalAppScript struct {
	Path     string `json:"path"`
	Checksum string `json:"checksum,omitempty" desc:"Checksum is its SHA-256 (trust is keyed to it)."`
}

type ProgramView struct {
	Executable string              `json:"executable" desc:"Executable is the app's copy, the one that runs."`
	Checksum   string              `json:"checksum,omitempty" desc:"Checksum is the executable's SHA-256 (trust is keyed to it)."`
	Args       []string            `json:"args"`
	Writes     bool                `json:"writes" desc:"Writes is whether it can change anything: a dry run passes it\n--dry-run; one that doesn't write runs as it is. WritesText says it in\nwords."`
	WritesText string              `json:"writesText"`
	Secrets    []ProgramSecretView `json:"secrets"`
}

type ProgramSecretView struct {
	Name   string `json:"name"`
	Env    string `json:"env" desc:"Env is the environment variable it's passed as."`
	Stored bool   `json:"stored"`
}

func (st *SetupStepFacts) does(name string, args ...string) *Action {
	ac := st.Actions.add(name, args...)
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = shellQuote(a)
	}
	st.Commands = append(st.Commands, product.Command+" "+strings.Join(quoted, " "))
	return ac
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"\\$`!*?[]{}()<>|&;#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type TurnOn struct {
	SetupStepFacts
	Resumes bool
	Resume  string
	Resumed string
}

type Finding struct {
	Area    string `json:"area" jsonschema:"enum=scheduler,enum=remote,enum=secrets,enum=usage,enum=notifications,enum=routine,enum=hook,enum=app,enum=run,enum=data" desc:"Area is what it's about, one of its values: app is an external app, data the data folder."`
	Subject string `json:"subject"`
	runstatus.Problem
	Warning bool `json:"warning,omitempty" desc:"Warning is a finding that doesn't make the status red, nor doctor\nfail, but wants doing: a prompt without an outcome contract, or\na notification waiting for me to acknowledge it (health attention)."`
}

type DoctorOutput struct {
	OK       bool      `json:"ok" desc:"OK is that there are no findings but warnings."`
	Findings []Finding `json:"findings"`
}

func (o DoctorOutput) Problems() int {
	n := 0
	for _, f := range o.Findings {
		if !f.Warning {
			n++
		}
	}
	return n
}
