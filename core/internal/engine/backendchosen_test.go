package engine

import (
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func TestABackendNotChosenIsSetupButNoneIsAChoice(t *testing.T) {
	a := testApp(t)
	setup := func() []string {
		t.Helper()
		top := a.graph.backend()
		if err := sensedNow(a, a.graph.backend(), readBackend); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range top.Verdict().Problems {
			if p.Setup {
				out = append(out, p.What.String())
			}
		}
		return out
	}
	if got := setup(); len(got) != 1 {
		t.Fatalf("nothing chosen: %v", got)
	}
	if err := (settings.Store{Path: a.Layout.Config()}).Set("llm.backend", "none"); err != nil {
		t.Fatal(err)
	}
	a.Reread()
	told(t, a)
	if got := setup(); len(got) != 0 {
		t.Fatalf("none chosen: %v", got)
	}
}
