package views

import (
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type OptionalPage struct {
	product.Page
	Installed  bool    `json:"installed"`
	CanInstall bool    `json:"canInstall" desc:"CanInstall is whether installing it would do something: it isn't installed,\nor something it works with isn't there any more, or is new. False while something is in\nthe way, which note then says."`
	Note       string  `json:"note,omitempty" desc:"Note says what there is to know about installing it, or of it as it's\ninstalled: what's in the way, what it lacks, and what of mine it uses instead of its own."`
	Actions    Actions `json:"actions,omitempty" desc:"Actions are what can be done: while canInstall, review, whose output is\nwhat to agree to, and install; once it's installed, uninstall."`
}

type PageReview struct {
	product.Page
	Installed    bool            `json:"installed"`
	Note         string          `json:"note,omitempty" desc:"Note says what's there already and is trusted with it, which of that stays\noff as I had paused it, and what of mine it uses instead of its own."`
	Warnings     []string        `json:"warnings,omitempty" desc:"Warnings are what to know of its automations before they're turned on."`
	Dependencies []DependencyRow `json:"dependencies" desc:"Dependencies are the permissions its automations need from the OS."`
	Review       *ReviewView     `json:"review,omitempty" desc:"Review is what a yes trusts, each with what it runs or can reach, and what\nstill keeps its automations from running afterwards."`
	Actions      Actions         `json:"actions,omitempty" desc:"Actions has install, which installs exactly what's reviewed here, trusts it\nand turns it on, or nothing if any of it has changed since. Absent when there's nothing left to install, trust or turn on."`
}

func OptionalPages(facts []engine.PageFacts) []OptionalPage { return each(facts, optionalPage) }

func optionalPage(f engine.PageFacts) OptionalPage {
	blocked := !f.Blocked.IsZero()
	lacks := f.Installed && len(f.Missing) > 0
	is := OptionalPage{Page: f.Page, Installed: f.Installed, CanInstall: !blocked && (!f.Installed || lacks)}
	if is.CanInstall {
		is.Actions = Actions{{Name: "review", Label: actionLabels["review"], Command: []string{"pages", "review", f.ID}}, installsPage(f.Page, f.Installed)}
	}
	if f.Installed {
		is.Actions = append(is.Actions, uninstallsPage(f))
	}
	var notes []string
	if lacks {
		notes = append(notes, "It works with the "+strings.Join(f.Missing, ", the ")+", which you don't have.")
	}
	if blocked && (lacks || !f.Installed) {
		notes = append(notes, "It can't be installed: "+Say(f.Blocked)+".")
	}
	for _, k := range f.Kept {
		if k.Another && !blocked {
			notes = append(notes, NotItsOwn(k, f.Title))
		}
	}
	is.Note = strings.Join(notes, " ")
	return is
}

func installsPage(p product.Page, installed bool, flags ...string) Action {
	label := "Install…"
	if installed {
		label = "Add what's missing…"
	}
	return Action{Name: "install", Label: label, Review: true, Command: append([]string{"pages", "install", p.ID, "--yes"}, flags...),
		Confirm: &Confirm{Title: "Install, Trust and Turn On", Text: "It installs, trusts and turns on what's listed above."}}
}

func uninstallsPage(f engine.PageFacts) Action {
	command, copies := []string{"pages", "uninstall", f.ID}, ""
	if len(f.Copies) > 0 {
		var called, names []string
		for _, c := range f.Copies {
			called, names = append(called, c.Kind+" "+c.Name), append(names, c.Name)
		}
		command = append(command, "--copies", strings.Join(names, ","))
		copies = " What you made from its templates goes too: the " + strings.Join(called, ", the ") + "."
	}
	return Action{Name: "uninstall", Label: actionLabels["uninstall"], Command: command, Confirm: &Confirm{Title: "Uninstall " + f.Title + "?",
		Text: "Its page and the automations added with it are removed, with their settings and any changes you made to them." + copies +
			" What they saved and their run history are kept."}}
}

func ReviewOfPage(f engine.PageReview, now time.Time) PageReview {
	v := PageReview{Page: f.Page, Installed: f.Installed, Dependencies: []DependencyRow{}}
	rows := dependencyRows(f.Things)
	for i, d := range f.Things {
		if d.Automation != nil {
			rows[i].Automation = new(Hook(*d.Automation, now))
		}
	}
	v.Review = review(f.Title, rows, f.Unmet)
	for i, r := range v.Review.Trusts {
		if r.Automation == nil {
			continue
		}
		if r.Automation.About != "" {
			v.Review.Trusts[i].TrustedTooText = r.Automation.About
		}
		for _, w := range r.Automation.Warnings {
			v.Warnings = append(v.Warnings, r.Name+": "+w)
		}
		for _, needs := range r.Automation.Dependencies {
			if needs.Permission != nil && !slices.ContainsFunc(v.Dependencies, func(d DependencyRow) bool { return d.Name == needs.Name }) {
				v.Dependencies = append(v.Dependencies, needs)
			}
		}
	}
	var notes []string
	if len(f.There) > 0 {
		notes = append(notes, "Already there, and trusted and turned on with it: "+strings.Join(f.There, ", ")+".")
	}
	if len(f.Paused) > 0 {
		notes = append(notes, "Already there, and trusted with it, but still off as you paused it: "+strings.Join(f.Paused, ", ")+".")
	}
	for _, k := range f.Kept {
		if k.Another {
			notes = append(notes, NotItsOwn(k, f.Title))
		}
	}
	v.Note = strings.Join(notes, " ")
	if !f.Installed || len(f.Things) > 0 {
		v.Actions = Actions{installsPage(f.Page, f.Installed, "--shown", f.Shown)}
	}
	return v
}

func NotItsOwn(k engine.KeptInstalled, of string) string {
	return "The " + k.Kind + " " + k.Name + " you have isn't the one that comes with it: check that it does what " + of + " needs."
}
