package views

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func HookReview(f engine.HookFacts, unmet []runstatus.Reason, now time.Time) HookView {
	v := Hook(f, now)
	v.Review = review(v.Name, v.Dependencies, unmet)
	return v
}

func StreamReview(f engine.StreamFacts, unmet []runstatus.Reason) StreamView {
	v := Stream(f)
	v.Review = review(v.Name, v.Dependencies, unmet)
	return v
}

func review(name string, needs []DependencyRow, unmet []runstatus.Reason) *ReviewView {
	r := ReviewView{Trusts: trustedWith(name, needs), Unmet: unmet}
	if len(r.Trusts) > 0 {
		r.TrustsTitle = "Trusted with it"
	}
	if len(r.Unmet) > 0 {
		r.UnmetTitle = "After this, it still won't run, because:"
	}
	return &r
}

func trustedWith(name string, needs []DependencyRow) []DependencyRow {
	var trusts []DependencyRow
	var users [][]string
	var visit func(user string, rows []DependencyRow)
	visit = func(user string, rows []DependencyRow) {
		for _, r := range rows {
			if !r.TrustedToo {
				continue
			}
			at := slices.IndexFunc(trusts, func(t DependencyRow) bool { return t.Called == r.Called && t.Name == r.Name })
			if at >= 0 {
				users[at] = append(users[at], user)
				continue
			}
			trusts, users = append(trusts, r), append(users, []string{user})
			if r.Automation != nil {
				visit(r.Name, r.Automation.Dependencies)
			}
		}
	}
	visit(name, needs)
	for i, r := range trusts {
		trusts[i].Title = "The " + r.Called + " " + r.Name
		trusts[i].TrustedTooText = trustedTooText(r, users[i])
	}
	return trusts
}

func trustedTooText(r DependencyRow, users []string) string {
	by := words.Listed(users, "and")
	switch {
	case r.Automation != nil && len(users) == 1:
		return by + " relies on it."
	case r.Automation != nil:
		return by + " rely on it."
	case r.Stream != nil:
		return "It tells " + by + " something happened."
	case r.App != nil:
		return "Used by " + by + ". Its scripts check whether it's running, start it and stop it."
	case r.Plugin != nil:
		return "It gives " + by + " tools."
	case r.Dataset != nil:
		is := "Used by " + by + ". It decides what can be written to it, and how long that's kept."
		if r.Dataset.Migrate != nil {
			is += " Its migrate script converts the files of an earlier version."
		}
		return is
	}
	return "Used by " + by + "."
}
