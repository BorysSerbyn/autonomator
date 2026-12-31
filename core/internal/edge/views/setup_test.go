package views

import (
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestOpeningTheAppShowsItsLandingPageOnceSetupIsDone(t *testing.T) {
	t.Cleanup(func() { product.Landing = "" })
	shown := []product.Page{{ID: "today"}}
	for landing, want := range map[string]runstatus.Target{
		"":              {Action: "show-app"},
		"today":         {Action: "show-page", Page: "today"},
		"not installed": {Action: "show-app"},
	} {
		product.Landing = landing
		if got := Setup(nil, shown).Open; got != want || !got.Complete() {
			t.Errorf("landing on %q: %+v", landing, got)
		}
		if got := Setup([]engine.SetupProblem{{}}, shown).Open; got != (runstatus.Target{Action: "show-setup"}) {
			t.Errorf("landing on %q with setup to do: %+v", landing, got)
		}
	}
}
