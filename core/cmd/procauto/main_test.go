package main

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/BorysSerbyn/process-automator/core/internal/agent"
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

// A new install requires the Claude Code the newest implementation is for.
func TestInstallerRequiresNewestClaudeCode(t *testing.T) {
	install := assignments(t, "../../../install.sh", `^([A-Z_]+)=(.*)$`)
	if got, want := install["CLAUDE_CODE_MIN"], agent.NewestClaudeCode().Since().String(); got != want {
		t.Fatalf("install.sh's CLAUDE_CODE_MIN is %q, but the newest Claude Code implementation is for %s", got, want)
	}
	ps := assignments(t, "../../../install.ps1", psAssignment)
	if got, want := ps["CLAUDE_CODE_MIN"], agent.NewestClaudeCode().Since().String(); got != want {
		t.Fatalf("install.ps1's CLAUDE_CODE_MIN is %q, but the newest Claude Code implementation is for %s", got, want)
	}
}

// psAssignment is install.ps1's top-level $VAR = 'value' lines.
const psAssignment = `^\$([A-Z_]+)\s*=\s*'(.*)'\s*$`
