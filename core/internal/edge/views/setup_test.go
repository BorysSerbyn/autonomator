package views

import (
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func TestOpeningTheAppShowsItsLandingPageOnceSetupIsDone(t *testing.T) {
	for landing, want := range map[string]runstatus.Target{
		"":      {Action: "show-app"},
		"today": {Action: "show-page", Page: "today"},
	} {
		if got := Setup(engine.ToSetUp{Landing: landing}).Open; got != want || !got.Complete() {
			t.Errorf("landing on %q: %+v", landing, got)
		}
		if got := Setup(engine.ToSetUp{Problems: []engine.SetupProblem{{}}, Landing: landing}).Open; got != (runstatus.Target{Action: "show-setup"}) {
			t.Errorf("landing on %q with setup to do: %+v", landing, got)
		}
	}
}

func TestASetupRowHasOneButton(t *testing.T) {
	left := []engine.SetupProblem{
		{Reason: runstatus.Reason{Text: "no provider fits"}, FixSaid: said.T("add `", said.Cmd("providers", "add", "codex"), "` or `", said.Cmd("providers", "add", "claude-code"), "`")},
		{Reason: runstatus.Reason{Text: "its URL is wrong"}, FixSaid: said.T(said.Cmd("settings", "set", "providers.desk.url", "<url>"))},
		{Reason: runstatus.Reason{Text: "turn it on yourself"}, FixSaid: said.T("in System Settings")},
	}
	left[0].Step.Title, left[0].Step.Button = "None fits", "Set Up…"
	left = append(left, engine.SetupProblem{FixSaid: said.T(said.Cmd("providers", "install", "here"))})
	rows := Setup(engine.ToSetUp{Problems: left}).Problems
	if rows[0].Title != "None fits" || rows[0].Button == nil || rows[0].Button.Name != "add" || rows[0].Button.Label != "Set Up…" || len(rows[0].Actions) != 2 || rows[0].Actions[0].Label != "Add Codex" {
		t.Errorf("one to choose: %+v", rows[0])
	}
	if rows[1].Title != "Its URL is wrong" || rows[1].Button != nil || rows[1].Actions[0].Setting != "providers.desk.url" {
		t.Errorf("a setting: %+v", rows[1])
	}
	if rows[2].Button != nil || len(rows[2].Actions) != 0 {
		t.Errorf("nothing to press: %+v", rows[2])
	}
	if b := rows[3].Button; b == nil || b.Name != "add" || !slices.Equal(b.Command, []string{"providers", "install", "here", "--yes"}) {
		t.Errorf("one that's installed first: %+v", b)
	}
}

func TestWhatsOfferedSaysWhatItsFor(t *testing.T) {
	found := engine.ProviderOffers{Each: []engine.ProviderOffer{
		{Name: "claude-code", Title: "Claude Code", NotInstalled: true, State: llm.State{Problem: said.T("install it and sign in to it with `claude login`")}},
		{Name: "codex", Title: "Codex"},
		{Name: "ollama", Title: "Ollama", URL: "http://localhost:11434/v1", Served: llm.Served{Problem: "nothing answers"}},
	}}
	offered := func(lacking ...engine.LacksAProvider) (all []ProviderOfferView, first string) {
		found.Lacking = lacking
		all = ProviderOffers(found)
		for _, o := range all {
			if o.Suggested {
				first += o.Title
			}
		}
		return all, first
	}
	if all, first := offered(); first != "Codex" || slices.ContainsFunc(all, func(o ProviderOfferView) bool { return o.Fits != "" || o.Choice != o.Title }) {
		t.Errorf("with nothing waiting, %s comes first: %+v", first, all)
	}
	standup, brief := engine.LacksAProvider{Name: "standup", Accepts: []string{"ollama", "claude-code"}}, engine.LacksAProvider{Name: "brief", Accepts: []string{"claude-code"}}
	if _, first := offered(standup); first != "Ollama" {
		t.Errorf("none it accepts is ready, and %s comes first", first)
	}
	all, first := offered(standup, brief)
	if first != "Claude Code" || all[0].Choice != "Claude Code (works with 2 automations)" || all[0].Fits != "standup and brief can run on it." || all[0].Needs != "Install it and sign in to it." {
		t.Errorf("one for both: %s first, %+v", first, all[0])
	}
	if all[1].Choice != "Codex" || all[1].Fits != "standup accepts only Ollama or Claude Code. brief accepts only Claude Code." {
		t.Errorf("one for neither: %+v", all[1])
	}
	if all[2].Fits != "standup can run on it. brief accepts only Claude Code." {
		t.Errorf("one for one of them: %+v", all[2])
	}
	if all, first := offered(engine.LacksAProvider{Name: "standup", Accepts: []string{"desk", "claude-code"}}); first != "Claude Code" || all[3].Fits != "standup can run on one called desk." {
		t.Errorf("a server of my own: %s first, %+v", first, all[3])
	}
	if _, first := offered(engine.LacksAProvider{Name: "standup", Accepts: []string{"codex", "claude-code"}}); first != "Codex" {
		t.Errorf("one that's ready: %s first", first)
	}
	found.Each[2].Added = []string{"desk"}
	if all, first := offered(); all[2].CanAdd || first == "Ollama" {
		t.Errorf("one added under another name is offered again: %s first, %+v", first, all[2])
	}
	if all, first := offered(engine.LacksAProvider{Name: "standup", Accepts: []string{"ollama"}}); !all[2].CanAdd || first != "Ollama" {
		t.Errorf("one added under another name than it's accepted by: %s first, %+v", first, all[2])
	}
	found.Each[1].NameProblem = "codex is taken"
	if all, first := offered(engine.LacksAProvider{Name: "standup", Accepts: []string{"codex"}}); all[1].CanAdd || !all[1].NameTaken || first != "Codex" || all[1].State != "There's already a sign-in called codex" {
		t.Errorf("one whose name is taken: %s first, %+v", first, all[1])
	}
	found.Each[1].NameProblem = ""
	known := api.KnownAPIs
	t.Cleanup(func() { api.KnownAPIs = known })
	api.KnownAPIs = nil
	if all, first := offered(engine.LacksAProvider{Name: "fresh", Accepts: []string{api.Apple}}); first != "Codex" || all[3].Choice != "Another server" ||
		all[3].Fits != "fresh accepts only Apple Intelligence, which this computer can't have. Another can be listed on its page." {
		t.Errorf("one this computer can't have: %s first, %+v", first, all[3])
	}
	found.Each[1].State.Problem = said.T((&llm.TooOldError{CLI: "Codex", Update: "`npm install codex`"}).Error())
	if all, _ := offered(); !strings.HasSuffix(all[1].State, ", so update it") {
		t.Errorf("one that's too old: %s", all[1].State)
	}
}
