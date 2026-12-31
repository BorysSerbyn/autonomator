//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const promptOf = "---\nautonomator.llmProviders: [claude-code]\nautonomator.schedule: 0 9 1 1 *\nautonomator.outcome: {done: It went., nothingToDo: []}\n"

func diaryTemplates(t *testing.T, started string) map[string]string {
	server := "#!/bin/sh\ntouch '" + started + "'\n" + pluginEnv + "=good exec '" + ok(os.Executable())(t) + "'\n"
	return map[string]string{
		"acme/data/diary/template.yaml":  "version: \"1\"\n",
		"acme/data/diary/dataset.yaml":   daysDataset,
		"acme/tools/diary/template.yaml": "version: \"1\"\n",
		"acme/tools/diary/plugin.yaml":   "description: My days\ncommand: ./bin/server\ndatasets: [diary]\n",
		"acme/tools/diary/bin/server":    server,
		"acme/tools/diary/words.txt":     "beside its code\n",
		"acme/collect/template.yaml":     "version: \"1\"\n",
		"acme/collect/program.yaml":      "executable: ./run\nwrites: true\nschedule: \"0 9 1 1 *\"\ndatasets: [diary]\n",
		"acme/collect/run":               "#!/bin/sh\ntrue\n",
		"acme/plan.prompt":               promptOf + "autonomator.servers: [diary]\nautonomator.relies-on: [collect]\ntools: [write_thing]\n---\nPlan.\n",
		"acme/report/template.yaml":      "version: \"1\"\nparams: [{name: project, type: string}]\n",
		"acme/report/hook.prompt": promptOf + "autonomator.servers: [diary]\nautonomator.relies-on: [plan]\n" +
			"autonomator.fixed: {diary: {project: \"{{project}}\"}}\ntools: [read_thing, write_thing]\n---\nReport.\n",
	}
}

func TestOneTemplateSetsUpEverythingItNeeds(t *testing.T) {
	cfg := enginetest.Fixture(t, nil, nil).Layout.Config()
	started := filepath.Join(t.TempDir(), "started")
	dir := useTemplates(t, diaryTemplates(t, started))
	stop := enginetest.Daemon(t, cfg)

	var listed []string
	for _, r := range cliJSON[[]views.TemplateInfo](t, cfg, "templates", "list") {
		listed = append(listed, r.ID)
	}
	if !slices.Equal(listed, []string{"acme/collect", "acme/plan", "acme/report", "acme/tools/diary"}) {
		t.Fatalf("listed %v", listed)
	}

	got := cliJSON[InstallOutput](t, cfg, "templates", "install", "acme/report", "--set", "project=acme")
	var also []string
	for _, x := range got.Also {
		also = append(also, x.Kind+" "+x.Name)
	}
	if !slices.Equal(also, []string{"dataset diary", "plugin diary", "program collect", "routine plan"}) {
		t.Fatalf("brought %v", also)
	}
	if _, err := os.Stat(started); err == nil {
		t.Fatal("a plugin nobody trusted was started")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(cfg), "plugins", "diary", "words.txt")); err != nil {
		t.Fatal(err)
	}
	review := mustCLI(t, cfg, "automations", "trust", "report", "--check")
	if !strings.Contains(review, `diary's project is always "acme"`) || strings.Count(review, "Trusting the plugin diary lets it use") != 1 {
		t.Errorf("the review:\n%s", review)
	}
	mustCLI(t, cfg, "automations", "trust", "report", "--yes", "--resume")
	mustCLI(t, cfg, "automations", "resume", "plan")
	mustCLI(t, cfg, "automations", "resume", "collect")
	says := func(name string) views.HookView { return cliJSON[views.HookView](t, cfg, "automations", "show", name) }
	mustCLI(t, cfg, "plugins", "check", "diary")
	if is := says("report"); is.Health == runstatus.HealthError || is.WontRun != "" || !is.Trusted {
		t.Fatalf("turned on, it's %s: %s", is.Health, problemsSaid(is.Problems))
	}

	mustCLI(t, cfg, "settings", "set", "automations.report.builtinTools", "Bash")
	if is := says("report"); !strings.Contains(problemsSaid(is.Problems), "could get around what it fixes for diary") {
		t.Errorf("with a shell beside a value it's held to: %s", problemsSaid(is.Problems))
	}
	mustCLI(t, cfg, "settings", "reset", "automations.report.builtinTools")

	if out, err := cliIn(t, cfg, `{"text": "a"}`, "datasets", "files", "write", "diary", "days/mon.json"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	stop()
	putTemplates(t, dir, map[string]string{
		"acme/data/diary/dataset.yaml": strings.Replace(daysDataset, "version: 1", "version: 2\nmigrate: ./migrate", 1),
		"acme/data/diary/migrate":      "#!/bin/sh\nsed -i.was s/a/b/ days/mon.json && rm days/mon.json.was\n",
		"acme/tools/diary/words.txt":   "new words\n",
	})
	stop = enginetest.Daemon(t, cfg)
	ups := map[string]engine.TemplateUpdate{}
	for _, u := range cliJSON[[]engine.TemplateUpdate](t, cfg, "templates", "outdated") {
		ups[u.ID] = u
	}
	if u := ups["plugin:diary"]; len(ups) != 2 || !slices.Equal(u.With, []string{"dataset:diary"}) || u.Edited != engine.EditedNo {
		t.Fatalf("offered %+v", ups)
	}
	cliFails(t, cfg, "plugin:diary", "templates", "override", "diary")
	for _, o := range cliJSON[OverrideOutput](t, cfg, "templates", "override", "plugin:diary").Overridden {
		if !o.Trusted {
			t.Errorf("%s lost its trust", o.ID)
		}
	}
	read := func() string {
		out, _ := cli(t, cfg, "datasets", "files", "read", "diary", "days/mon.json")
		return out
	}
	if is := waitFor(t, read, `{"text": "b"}`); is != `{"text": "b"}` {
		t.Fatalf("what was in the dataset isn't converted: %q", is)
	}

	putTemplates(t, dir, map[string]string{"acme/next.prompt": promptOf + "autonomator.relies-on: [report]\nautonomator.parameters: [{name: project, type: string}]\n---\n{{project}}\n"})
	cliSays(t, cfg, "the automation report was installed with the project acme and stays so", "templates", "install", "acme/next", "--set", "project=globex")

	mine := filepath.Join(filepath.Dir(cfg), "automations", "prompts", "report.prompt")
	must(t, os.WriteFile(mine, []byte(strings.Replace(string(ok(os.ReadFile(mine))(t)), `"acme"`, `"other"`, 1)), 0o600))
	enginetest.FilesChanged(t, enginetest.Load(t, cfg))
	cliFails(t, cfg, "isn't trusted", "run", "report")
	cliSays(t, cfg, `fixes diary's project to "other", not "acme"`, "automations", "trust", "report", "--check")
	stop()
}

func TestATemplateThatCantBeInstalledWholeLeavesNothing(t *testing.T) {
	cfg := enginetest.Fixture(t, nil, nil).Layout.Config()
	data := filepath.Dir(cfg)
	files := diaryTemplates(t, filepath.Join(t.TempDir(), "started"))
	files["acme/report/hook.prompt"] = strings.Replace(files["acme/report/hook.prompt"], "servers: [diary]", "servers: [diary, elsewhere]", 1)
	dir := useTemplates(t, files)
	enginetest.Daemon(t, cfg)
	install := []string{"templates", "install", "acme/report", "--set", "project=acme"}
	cliFails(t, cfg, "elsewhere", install...)
	for _, left := range []string{"datasets/diary", "plugins/diary", "automations/programs/collect", "automations/prompts/plan.prompt", "automations/prompts/report.prompt"} {
		if _, err := os.Stat(filepath.Join(data, left)); err == nil {
			t.Errorf("%s is left behind", left)
		}
	}

	files["acme/report/hook.prompt"] = strings.Replace(files["acme/report/hook.prompt"], ", elsewhere", "", 1)
	putTemplates(t, dir, files)
	mustCLI(t, cfg, "streams", "add", "plan", "--from", routineFiles(t, "stream.yaml", "executable: ./prog\nmode: live\n", "prog", "true\n"))
	cliFails(t, cfg, "already exists", install...)
	if rows := cliJSON[[]views.DatasetView](t, cfg, "datasets", "list"); len(rows) != 0 {
		t.Errorf("installed %+v before finding a name was taken", rows)
	}
	mustCLI(t, cfg, "streams", "delete", "plan")
	own := strings.Replace(daysDataset, "forever", "14d", 1)
	mustCLI(t, cfg, "datasets", "add", "diary", "--from", datasetFiles(t, own))
	mine := cliJSON[views.DatasetView](t, cfg, "datasets", "show", "diary").Path
	got := cliJSON[InstallOutput](t, cfg, install...)
	if !slices.Equal(got.Kept, []engine.KeptInstalled{{Kind: "dataset", Name: "diary", Another: true}}) || string(ok(os.ReadFile(mine))(t)) != own {
		t.Errorf("kept %+v", got.Kept)
	}
}

func TestAnUpdateIsTakenWholeWithTheValuesAlreadyThereOrNotAtAll(t *testing.T) {
	cfg := enginetest.Fixture(t, nil, nil).Layout.Config()
	data := filepath.Dir(cfg)
	files := diaryTemplates(t, filepath.Join(t.TempDir(), "started"))
	parameters := "autonomator.parameters: [{name: project, type: string}]\n"
	files["acme/brief.prompt"] = promptOf + parameters + "autonomator.servers: [diary]\ntools: [read_thing]\n---\nBrief {{project}}.\n"
	dir := useTemplates(t, files)
	stop := enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "templates", "install", "acme/brief", "--set", "project=acme")
	mustCLI(t, cfg, "automations", "trust", "brief", "--yes", "--resume")
	if out, err := cliIn(t, cfg, `{"text": "a"}`, "datasets", "files", "write", "diary", "days/mon.json"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	updated := func(files map[string]string) {
		stop()
		putTemplates(t, dir, files)
		stop = enginetest.Daemon(t, cfg)
	}
	works := files["acme/tools/diary/bin/server"]
	updated(map[string]string{
		"acme/data/diary/dataset.yaml": strings.Replace(daysDataset, "version: 1", "version: 2\nmigrate: ./migrate", 1),
		"acme/data/diary/migrate":      "#!/bin/sh\nsed -i.was s/a/b/ days/mon.json && rm days/mon.json.was\n",
		"acme/tools/diary/bin/server":  "#!/bin/sh\nexit 1\n",
		"acme/brief.prompt":            promptOf + parameters + "autonomator.servers: [diary]\nautonomator.relies-on: [fetch]\ntools: [read_thing]\n---\nBrief {{project}} now.\n",
		"acme/fetch/template.yaml":     "version: \"1\"\nparams: [{name: project, type: string, default: none}]\n",
		"acme/fetch/program.yaml":      "executable: ./run\nwrites: false\nschedule: \"0 9 1 1 *\"\nargs: [\"{{project}}\"]\n",
		"acme/fetch/run":               "#!/bin/sh\ntrue\n",
	})
	read := func() string {
		out, _ := cli(t, cfg, "datasets", "files", "read", "diary", "days/mon.json")
		return out
	}
	brief := filepath.Join(data, "automations", "prompts", "brief.prompt")
	was := string(ok(os.ReadFile(brief))(t))
	asItWas := func(after string) {
		t.Helper()
		if is := string(ok(os.ReadFile(brief))(t)); is != was {
			t.Errorf("%s, brief is now:\n%s", after, is)
		}
		if is := cliJSON[views.DatasetView](t, cfg, "datasets", "show", "diary"); is.Version != 1 || !is.Trusted || read() != `{"text": "a"}` {
			t.Errorf("%s, the dataset is %+v, and holds %s", after, is, read())
		}
		if _, err := os.Stat(filepath.Join(data, "automations", "programs", "fetch")); err == nil {
			t.Errorf("%s, fetch is left behind", after)
		}
		if u := outdated(t, cfg)["brief"]; u.Edited != engine.EditedNo || u.Blocked != "" {
			t.Errorf("%s, it's offered as %+v", after, u)
		}
	}
	cliFails(t, cfg, "the plugin diary", "templates", "override", "brief")
	asItWas("once its plugin's trial failed")

	updated(map[string]string{"acme/tools/diary/bin/server": works + "# new\n"})
	must(t, os.Chmod(filepath.Dir(brief), 0o500))
	_, err := cli(t, cfg, "templates", "override", "brief")
	must(t, os.Chmod(filepath.Dir(brief), 0o700))
	if err == nil {
		t.Fatal("it was put where nothing can be written")
	}
	asItWas("once the last of it couldn't be written")

	for _, o := range cliJSON[OverrideOutput](t, cfg, "templates", "override", "brief").Overridden {
		if o.Trusted == o.Added {
			t.Errorf("%s: %+v", o.ID, o)
		}
	}
	if args := cliJSON[views.HookView](t, cfg, "automations", "show", "fetch").Program.Args; !slices.Equal(args, []string{"acme"}) {
		t.Errorf("fetch is given %q, not brief's project", args)
	}
	if is := waitFor(t, read, `{"text": "b"}`); is != `{"text": "b"}` {
		t.Errorf("what was in the dataset isn't converted: %q", is)
	}
	stop()
}

func TestAPageIsInstalledWithOneReviewAndOneYes(t *testing.T) {
	cfg := enginetest.Fixture(t, nil, nil).Layout.Config()
	started := filepath.Join(t.TempDir(), "started")
	files := diaryTemplates(t, started)
	files["acme/ticks/template.yaml"] = "version: \"1\"\nbuild: {command: [cp, tick.sh, '{{output}}']}\n"
	files["acme/ticks/stream.yaml"] = "description: Time\nexecutable: ./tick\nmode: poll\ninterval: 5m\nevents: {tick: A tick}\n"
	files["acme/ticks/tick.sh"] = "#!/bin/sh\ntrue\n"
	useTemplates(t, files)
	was := product.Pages
	t.Cleanup(func() { product.Pages = was })
	product.Pages = []product.Page{{ID: "days", Title: "Days", Icon: "clock", Description: "Keeps my days", Templates: []string{"acme/plan", "acme/ticks"}}}
	enginetest.Daemon(t, cfg)

	refused, err := cli(t, cfg, "pages", "install", "days")
	for _, says := range []string{"Days: Keeps my days", "The automation collect is trusted with it.", "sha-256", "write_thing", "The plugin diary is trusted with it.", "The dataset diary is trusted with it.",
		"The stream ticks is trusted with it.", "streams/ticks/tick"} {
		if !strings.Contains(refused, says) {
			t.Errorf("the review doesn't say %q:\n%s", says, refused)
		}
	}
	if err == nil || !strings.Contains(err.Error(), "trusting is your decision") {
		t.Fatalf("without a yes: %v", err)
	}
	if rows := cliJSON[[]views.HookView](t, cfg, "automations", "list"); len(rows) > 0 {
		t.Fatalf("installed without a yes: %+v", rows)
	}

	swap(t, &askable, func() bool { return true })
	if said, err := cliIn(t, cfg, "\n", "pages", "install", "days"); err == nil || !strings.Contains(said, "[y/N]") || !strings.Contains(err.Error(), "nothing changed") {
		t.Fatalf("Enter is taken for a yes: %v\n%s", err, said)
	}
	if rows := cliJSON[[]views.HookView](t, cfg, "automations", "list"); len(rows) > 0 {
		t.Fatalf("installed by pressing Enter: %+v", rows)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(cfg), "built-for-review", "*")); len(left) > 0 {
		t.Errorf("a no left %v", left)
	}

	review := cliJSON[views.PageReview](t, cfg, "pages", "review", "days")
	if _, err := os.Stat(filepath.Join(filepath.Dir(cfg), "built-for-review", "days")); err != nil {
		t.Errorf("a review keeps nothing it built: %v", err)
	}
	i := slices.IndexFunc(review.Actions, func(a views.Action) bool { return a.Name == "install" })
	done := cliJSON[engine.PageChanged](t, cfg, review.Actions[i].Command...)
	if len(done.Added) != 5 {
		t.Fatalf("%+v", done)
	}
	for _, name := range []string{"plan", "collect"} {
		if v := cliJSON[views.HookView](t, cfg, "automations", "show", name); !v.Trusted || !v.Enabled {
			t.Errorf("%s: trusted %v, on %v", name, v.Trusted, v.Enabled)
		}
	}
	if _, err := cli(t, cfg, "pages", "install", "days", "--yes", "--shown", "another"); err == nil || !strings.Contains(err.Error(), "review it again") {
		t.Errorf("installed by another review's yes: %v", err)
	}
	if again := mustCLI(t, cfg, "pages", "install", "days"); !strings.Contains(again, "Installed days.") {
		t.Errorf("again, with nothing left to agree to: %s", again)
	}
}

func TestAPluginThatCantRunHereIsLeftOutWithWhatOnlyItNeeds(t *testing.T) {
	cfg := enginetest.Fixture(t, nil, nil).Layout.Config()
	files := diaryTemplates(t, filepath.Join(t.TempDir(), "started"))
	files["acme/tools/diary/template.yaml"] = "version: \"1\"\nplatforms: [plan9]\n"
	files["acme/data/diary/template.yaml"] = "version: \"1\"\nplatforms: [plan9]\n"
	files["acme/brief.prompt"] = promptOf + "autonomator.servers: [diary]\n---\nBrief.\n"
	useTemplates(t, files)
	enginetest.Daemon(t, cfg)
	if got := cliJSON[InstallOutput](t, cfg, "templates", "install", "acme/brief"); len(got.Also) != 0 {
		t.Errorf("brought %+v", got.Also)
	}
}
