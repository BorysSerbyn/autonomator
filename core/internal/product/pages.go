package product

import (
	"slices"

	"github.com/invopop/jsonschema"

	"github.com/BorysSerbyn/autonomator/core/internal/icons"
)

type Page struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Icon  string `json:"icon" desc:"Icon names the symbol it's shown with, one the graph draws its nodes\nas; each frontend maps it, one to one, to a symbol of its own."`
	Menu  bool   `json:"menu,omitempty" desc:"Menu is true when it has a row of its own in the menu, above Automations."`

	Description string   `json:"description,omitempty" desc:"Description says in a sentence what it's for, where it's offered."`
	Templates   []string `json:"templates,omitempty" desc:"Templates are the ones it works with. A page that has any is there only\nwhile it's installed, along with what they add; one with none always is."`
	Copies      []string `json:"copies,omitempty" desc:"Copies are the templates it makes automations of mine from, each under a\nname of its own. Installing the page makes none; uninstalling it removes all that were made."`
}

func (p Page) Optional() bool { return len(p.Templates) > 0 }

func (Page) JSONSchemaExtend(s *jsonschema.Schema) { icons.OnlyNamed(s, "icon") }

var Pages []Page

var Landing = ""

func PagesShown(installed []string) []Page {
	return slices.DeleteFunc(slices.Clone(Pages), func(p Page) bool { return p.Optional() && !slices.Contains(installed, p.ID) })
}

func OfAPage(template string) bool {
	return slices.ContainsFunc(Pages, func(p Page) bool { return slices.Contains(slices.Concat(p.Templates, p.Copies), template) })
}
