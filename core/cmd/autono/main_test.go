package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/agent"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

// The app's identity is said four times: here (the binary), in install.sh
// and install.ps1 (installing a release) and in the Makefile (packaging).
// They must agree.
func TestIdentityInStep(t *testing.T) {
	install := assignments(t, "../../../install.sh", `^([A-Z_]+)=(.*)$`)
	ps := assignments(t, "../../../install.ps1", psAssignment)
	mk := assignments(t, "../../../Makefile", `^([A-Z_]+)\s*\?=\s*(.*)$`)
	for _, c := range []struct{ what, got, want string }{
		{"install.ps1 NAME", ps["NAME"], app.Name},
		{"install.ps1 COMMAND", ps["COMMAND"], app.Command},
		{"install.ps1 FOLDER", ps["FOLDER"], app.Folder},
		{"install.ps1 REPO", ps["REPO"], app.ReleaseRepo},
		{"install.ps1 PUBLIC", ps["PUBLIC"], map[bool]string{true: "1"}[app.PublicReleases]},
		{"install.sh NAME", install["NAME"], app.Name},
		{"install.sh COMMAND", install["COMMAND"], app.Command},
		{"install.sh FOLDER", install["FOLDER"], app.Folder},
		{"install.sh REPO", install["REPO"], app.ReleaseRepo},
		{"install.sh TEAM_ID", install["TEAM_ID"], app.TeamID},
		{"install.sh PUBLIC", install["PUBLIC"], map[bool]string{true: "1"}[app.PublicReleases]},
		{"Makefile BUNDLE_PREFIX", mk["BUNDLE_PREFIX"], app.BundlePrefix},
	} {
		if c.got != c.want {
			t.Errorf("%s is %q, but the app's is %q", c.what, c.got, c.want)
		}
	}
}

// assignments are a file's top-level VAR=value lines, unquoted.
func assignments(t *testing.T, path, pattern string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(pattern)
	out := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		if m := re.FindStringSubmatch(line); m != nil {
			if _, seen := out[m[1]]; !seen {
				out[m[1]] = strings.Trim(strings.TrimSpace(m[2]), `"`)
			}
		}
	}
	return out
}

// The installers offer llm.backend's values, the default first, and check
// the Claude Code and Codex the newest implementations are for.
func TestInstallersInStepWithBackends(t *testing.T) {
	def, _ := settings.Lookup("llm.backend")
	backends := append([]string{def.Default.(string)}, slices.DeleteFunc(slices.Clone(def.Enum), func(b string) bool { return b == def.Default })...)
	want := map[string]string{
		"BACKENDS":        strings.Join(backends, " "),
		"CLAUDE_CODE_MIN": agent.NewestClaudeCode().Since().String(),
		"CODEX_MIN":       agent.NewestCodex().Since().String(),
	}
	for file, vars := range map[string]map[string]string{
		"install.sh":  assignments(t, "../../../install.sh", `^([A-Z_]+)=(.*)$`),
		"install.ps1": assignments(t, "../../../install.ps1", psAssignment),
	} {
		for k, v := range want {
			if vars[k] != v {
				t.Errorf("%s's %s is %q, want %q", file, k, vars[k], v)
			}
		}
	}
}

// psAssignment is install.ps1's top-level $VAR = 'value' lines.
const psAssignment = `^\$([A-Z_]+)\s*=\s*'(.*)'\s*$`

// The former names are in former.env beside install.sh, never in it: another
// app's install.sh is this one with its own names in the header, and
// mustn't inherit Autonomator's former ones (its installer would take a
// Process Automator install for its own).
func TestFormerNamesBesideInstallSh(t *testing.T) {
	for k := range assignments(t, "../../../install.sh", `^([A-Z_]+)=(.*)$`) {
		if strings.HasPrefix(k, "FORMER_") {
			t.Errorf("install.sh sets %s: the former names belong in former.env", k)
		}
	}
	former := assignments(t, "../../../former.env", `^([A-Z_]+)=(.*)$`)
	if former["FORMER_NAME"] == "" || former["FORMER_COMMAND"] == "" || former["FORMER_FOLDER"] == "" {
		t.Fatalf("former.env names no former app: %v", former)
	}
	if former["FORMER_COMMAND"] == app.Command || former["FORMER_FOLDER"] == app.Folder || former["FORMER_NAME"] == app.Name {
		t.Errorf("former.env's names are the app's own: %v", former)
	}
}
