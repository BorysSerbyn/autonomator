package product

import (
	"github.com/invopop/jsonschema"

	"github.com/BorysSerbyn/autonomator/core/internal/icons"
)

type Page struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Icon  string `json:"icon" desc:"Icon names the symbol it's shown with, one the graph draws its nodes\nas; each frontend maps it, one to one, to a symbol of its own."`
	Menu  bool   `json:"menu,omitempty" desc:"Menu is true when it has a row of its own in the menu, above Automations."`
}

func (Page) JSONSchemaExtend(s *jsonschema.Schema) { icons.OnlyNamed(s, "icon") }

var Pages []Page

var Landing = ""
