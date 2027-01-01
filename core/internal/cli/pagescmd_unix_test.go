//go:build unix

package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func TestUninstallingAPageSaysWhichOfMineGoWithIt(t *testing.T) {
	cfg := enginetest.Fixture(t, nil, nil).Layout.Config()
	files := map[string]string{}
	for _, name := range []string{"counts", "report"} {
		files["work/"+name+"/template.yaml"] = "description: Counts\n"
		files["work/"+name+"/program.yaml"] = "executable: ./run\nwrites: false\nschedule: \"0 3 1 1 *\"\n"
		files["work/"+name+"/run"] = "#!/bin/sh\ntrue\n"
	}
	useTemplates(t, files)
	swap(t, &product.Pages, []product.Page{{ID: "work", Title: "Work", Icon: "clock", Templates: []string{"work/counts"}, Copies: []string{"work/report"}}})
	enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "pages", "install", "work", "--yes")
	mustCLI(t, cfg, "templates", "install", "work/report", "--as", "monthly")
	mustCLI(t, cfg, "templates", "install", "work/report", "--as", "weekly")

	cliFails(t, cfg, "the automation monthly, the automation weekly", "pages", "uninstall", "work")
	actions := cliJSON[[]views.OptionalPage](t, cfg, "pages", "list")[0].Actions
	i := slices.IndexFunc(actions, func(a views.Action) bool { return a.Name == "uninstall" })
	if i < 0 || !strings.Contains(actions[i].Confirm.Text, "the automation monthly, the automation weekly") {
		t.Fatalf("doesn't say what goes: %+v", actions)
	}
	mustCLI(t, cfg, actions[i].Command...)
	if left := mustCLI(t, cfg, "automations", "list"); strings.Contains(left, "monthly") || strings.Contains(left, "weekly") || strings.Contains(left, "counts") {
		t.Fatalf("left:\n%s", left)
	}
}
