package cli

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestGuide(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	if out := mustCLI(t, cfg, "guide"); !strings.Contains(out, "automations ") || !strings.Contains(out, "hooks ") {
		t.Errorf("topics:\n%s", out)
	}
	cliFails(t, cfg, "", "guide", "nope")
	if out := mustCLI(t, cfg, "guide", "automations_create"); !strings.Contains(out, "--from") || !strings.Contains(out, "starts paused and untrusted") {
		t.Errorf("a tool's help:\n%s", out)
	}
	documented := map[string][]string{}
	for _, f := range prompts.Fields {
		documented["routines"] = append(documented["routines"], "`autonomator."+f.Name)
	}
	for _, f := range slices.Concat(settings.ScheduleFields, settings.RunFields, settings.PromptFields) {
		documented["routines"] = append(documented["routines"], "`autonomator."+f.Name+"`")
	}
	for _, f := range plugins.Fields {
		documented["plugins"] = append(documented["plugins"], "`"+f.Name+"` (")
	}
	for _, p := range permissions.All {
		documented["plugins"] = append(documented["plugins"], "`"+p.Name+"` (")
	}
	for _, f := range slices.Concat(programs.Fields, automations.TriggerFields) {
		documented["programs"] = append(documented["programs"], "`"+f.Name+"` (")
	}
	for _, f := range streams.Fields {
		documented["hooks"] = append(documented["hooks"], "`"+f.Name+"` (")
	}
	for _, f := range apps.Fields {
		documented["apps"] = append(documented["apps"], "`"+f.Name+"` (")
	}
	for _, f := range datasets.Fields {
		documented["datasets"] = append(documented["datasets"], "`"+f.Name+"` (")
	}
	for _, f := range settings.EventFields {
		documented["hooks"] = append(documented["hooks"], "`"+f.Name+"` (")
	}
	for topic, want := range documented {
		text := mustCLI(t, cfg, "guide", topic)
		var g GuideOutput
		if err := json.Unmarshal([]byte(mustCLI(t, cfg, "guide", topic, "--json")), &g); err != nil || len(g.Sections) < 2 || !strings.Contains(text, g.Sections[1].Text) {
			t.Errorf("%s --json: %v %+v", topic, err, g)
		}
		if strings.Contains(text, "%{") {
			t.Errorf("%s: a placeholder is left in the text", topic)
		}
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("guide %s lacks %s", topic, w)
			}
		}
	}
}

func TestGuideExamplesParse(t *testing.T) {
	read := func(name string) string {
		return string(ok(guideFiles.ReadFile("guide/" + name))(t))
	}
	blocks := func(src, fence string) []string {
		var out []string
		for _, part := range strings.Split(src, "```"+fence+"\n")[1:] {
			out = append(out, strings.SplitN(part, "```", 2)[0])
		}
		return out
	}
	if r, err := automations.Parse("new-notes", "routine.prompt", read("new-notes.prompt")); err != nil || len(r.Prompt.Servers) != 1 || len(r.Prompt.Tools) != 2 {
		t.Errorf("the example routine: %+v %v", r, err)
	}
	if _, err := automations.Parse("backup", "routine.yaml", blocks(read("programs.md"), "yaml")[0]); err != nil {
		t.Errorf("the example routine.yaml: %v", err)
	}
	yamls, prompts := blocks(read("hooks.md"), "yaml"), blocks(read("hooks.md"), "handlebars")
	w, err := streams.Parse("calendar", "stream.yaml", yamls[0])
	if err != nil || len(w.Events) == 0 {
		t.Fatalf("the example stream.yaml: %+v %v", w, err)
	}
	h, err := automations.Parse("open-meet", "routine.yaml", yamls[1])
	if _, declared := w.Events.Label(h.On.Type); err != nil || h.On.Stream != w.Name() || !declared {
		t.Errorf("the example routine.yaml: %+v %v", h.On, err)
	}
	if p, err := automations.Parse("triage", "routine.prompt", prompts[0]); err != nil || !p.Batch {
		t.Errorf("the example prompt on events: %+v %v", p, err)
	}
	if _, err := apps.Parse("photos", "app.yaml", blocks(read("apps.md"), "yaml")[0]); err != nil {
		t.Errorf("the example app.yaml: %v", err)
	}
	if _, err := datasets.Parse("field-notes", "dataset.yaml", blocks(read("datasets.md"), "yaml")[0]); err != nil {
		t.Errorf("the example dataset.yaml: %v", err)
	}
}
