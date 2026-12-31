package views

import (
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type OptionalPage struct {
	product.Page
	Installed  bool   `json:"installed"`
	CanInstall bool   `json:"canInstall" desc:"CanInstall is whether installing it would do something: it isn't installed,\nor something it works with isn't there any more, or is new. False while something is in\nthe way, which note then says."`
	Note       string `json:"note,omitempty" desc:"Note says what there is to know about installing it, or of it as it's\ninstalled: what's in the way, what it lacks, and what of mine it uses instead of its own."`
}

func OptionalPages(facts []engine.PageFacts) []OptionalPage { return each(facts, optionalPage) }

func optionalPage(f engine.PageFacts) OptionalPage {
	blocked := !f.Blocked.IsZero()
	lacks := f.Installed && len(f.Missing) > 0
	is := OptionalPage{Page: f.Page, Installed: f.Installed, CanInstall: !blocked && (!f.Installed || lacks)}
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

func NotItsOwn(k engine.KeptInstalled, of string) string {
	return "The " + k.Kind + " " + k.Name + " you have isn't the one that comes with it: check that it does what " + of + " needs."
}
