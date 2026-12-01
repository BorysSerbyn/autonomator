package loginitems

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/BorysSerbyn/process-automator/core/internal/product"
)

// The Run values' names are said twice: here (Labels), and in the
// Makefile's Windows install.env, which install-app.ps1 writes them by.
// They must agree.
func TestLabelsAreInstallEnvs(t *testing.T) {
	b, err := os.ReadFile("../../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?s)define WINDOWS_INSTALL_ENV\n(.*?)\nendef`).FindSubmatch(b)
	if block == nil {
		t.Fatal("the Makefile has no WINDOWS_INSTALL_ENV")
	}
	env := map[string]string{}
	for _, line := range strings.Split(string(block[1]), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			env[k] = strings.ReplaceAll(v, "$(CLI)", product.Command)
		}
	}
	labels := Labels()
	if env["UI_LABEL"] != labels["ui"] || env["SCHED_LABEL"] != labels["scheduler"] {
		t.Errorf("install.env names %q and %q, Labels %q and %q",
			env["UI_LABEL"], env["SCHED_LABEL"], labels["ui"], labels["scheduler"])
	}
}
