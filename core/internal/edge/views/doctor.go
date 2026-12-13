package views

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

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

func Doctor(f engine.DoctorFacts) DoctorOutput {
	out := DoctorOutput{OK: f.OK, Findings: make([]Finding, len(f.Findings))}
	for i, x := range f.Findings {
		out.Findings[i] = finding(x)
	}
	return out
}

func finding(f engine.Finding) Finding {
	out := Finding{Area: f.Area, Subject: f.Subject, Problem: f.Problem, Warning: f.Warning}
	problem(&out.Problem)
	if !f.WhySays.IsZero() {
		f.Why = Say(f.WhySays)
	}
	if f.Section != "" {
		out.Area = shownWords[f.Section].Noun
	}
	switch f.Kind {
	case "scheduler":
		out.Text = "isn't running, or stopped responding (run status isn't being refreshed)"
		out.Fix = "`" + product.Command + " login-items start` (opening " + product.Name + " runs it too); if it keeps stopping, `" +
			product.Command + " daemon` in a terminal shows why"
	case "waiting":
		out.Text = "waits for me to acknowledge it"
		out.Fix = "acknowledge it from its notification or Notifications in the app, or `" + product.Command + " notifications ack " + f.Name + "`"
	case "usage":
		out.Text = "scheduled runs don't start: " + f.Why
	case "migration":
		out.Text, out.Fix = f.Why, "fix what it says: the next command tries again"
	case "left":
		out.Text, out.Fix = "left as it was when converting what an earlier version left: "+f.Why, "fix what it says: the next command tries again"
	case "folder":
		out.Area, out.Subject, out.Text = edge.ClockNoun, edge.Tree+" folder", f.Why
	case "broken":
		out.Text, out.Fix = f.Why, "fix the file, or `"+product.Command+" "+edge.Tree+" delete "+f.Name+"` it"
	case "outcome":
		out.Text = f.Why
		out.Fix = "add " + prompts.Namespace + ".outcome to its prompt (`" + product.Command + " guide " + edge.Tree + "`), then `" +
			product.Command + " " + edge.Tree + " update " + f.Name + " --from <file>`"
	case "reauth":
		out.Text, out.Fix = "its last run needed a sign-in: "+f.Why, product.Command+" auth status shows which one"
	case "failed":
		out.Text, out.Fix = "its last run "+f.Why, "see it: "+product.Command+" runs show "+f.Name
	}
	return out
}
