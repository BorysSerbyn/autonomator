package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
)

// An app that was renamed (product.Former) moves an install made under its
// former names to its own: the installer stops and replaces the former login
// items, app and CLI link, and runs `migrate`, which does the rest with
// these: the data folder, the secrets, and what Claude Code and Codex run of
// it. Each step does what's left and nothing twice, so running it again is
// safe; a step that can't finish says what's left and why. A step whose
// former identifier is the app's own (a rename that kept it: only the name
// changed, say) has nothing to move, and does nothing.

// Migration steps.
const (
	MigrateStepData       = "data"
	MigrateStepSecrets    = "secrets"
	MigrateStepStatusLine = "statusline"
	MigrateStepClaudeMCP  = "claude-code"
	MigrateStepCodexMCP   = "codex"
)

// MigrationStep is what one step of moving a former install did.
type MigrationStep struct {
	// Step is which: data, secrets, statusline, claude-code (its MCP
	// server), codex (its MCP server).
	Step string `json:"step"`
	// Did says what it moved or changed; empty when there was nothing to do.
	Did string `json:"did,omitempty"`
	// Problem says what's left, and why; empty when nothing is.
	Problem string `json:"problem,omitempty"`
}

// Migration is what `migrate` did.
type Migration struct {
	// From is the app's former name (its own, when only its other names
	// changed); empty when it was never renamed (nothing to do).
	From  string          `json:"from,omitempty"`
	Steps []MigrationStep `json:"steps"`
}

// Problems is whether a step left something.
func (m Migration) Problems() bool {
	for _, s := range m.Steps {
		if s.Problem != "" {
			return true
		}
	}
	return false
}

// MigrateData moves the data folder the app had under its former name to
// its own (config.Folders), and leaves a link to it at the former path, so
// a process of the former version still running (the update that installed
// this one) and paths in my settings that name the former folder find it.
// Done already (the link is there), or no former folder: nothing. When the
// app's folder exists too, neither is touched. When the move fails (on
// Windows, a file in it still open), the former folder stays in use where
// it is (config.DefaultPath) until it can be moved.
func MigrateData() MigrationStep {
	step := MigrationStep{Step: MigrateStepData}
	own, former, err := config.Folders()
	if err != nil {
		step.Problem = err.Error()
		return step
	}
	if former == "" {
		return step
	}
	fi, err := os.Lstat(former)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return step
	case err != nil:
		step.Problem = err.Error()
		return step
	case !fi.IsDir():
		return step // the link left by the move (or a file: not the app's)
	}
	if ownInfo, err := os.Stat(own); err == nil {
		if formerInfo, err := os.Stat(former); err == nil && os.SameFile(ownInfo, formerInfo) {
			return step
		}
		step.Problem = fmt.Sprintf("both %s and %s are there: %s is used, and %s is left as it was (move what you need from it yourself)",
			own, former, own, former)
		return step
	} else if !errors.Is(err, fs.ErrNotExist) {
		step.Problem = err.Error()
		return step
	}
	if err := os.Rename(former, own); err != nil {
		step.Problem = fmt.Sprintf("couldn't move %s to %s (%v): it's used where it is until it can be moved", former, own, err)
		return step
	}
	step.Did = "moved " + former + " to " + own
	if err := linkFolder(own, former); err != nil {
		step.Did += fmt.Sprintf(" (no link left at %s: %v)", former, err)
	} else {
		step.Did += ", with a link to it at " + former
	}
	return step
}

// MigrateSecrets moves the secrets stored under the former name's service
// (from) to the app's (to): each is copied, read back, then removed from
// the former service (secrets.Move). The service kept (the command was):
// nothing.
func MigrateSecrets(from, to secrets.Store) MigrationStep {
	step := MigrationStep{Step: MigrateStepSecrets}
	if product.FormerBundleID() == "" {
		return step
	}
	res, err := secrets.Move(from, to)
	if err != nil {
		step.Problem = fmt.Sprintf("couldn't read the secrets of %s in %s: %v", product.FormerBundleID(), secrets.StoreName, err)
		return step
	}
	if len(res.Moved) > 0 {
		step.Did = fmt.Sprintf("moved %d secret(s) from %s to %s in %s: %s", len(res.Moved), product.FormerBundleID(),
			product.KeychainService(), secrets.StoreName, strings.Join(res.Moved, ", "))
	}
	if len(res.Left) > 0 {
		var left []string
		for k, err := range res.Left {
			left = append(left, k+" ("+err.Error()+")")
		}
		sort.Strings(left)
		step.Problem = fmt.Sprintf("left in %s under %s: %s", secrets.StoreName, product.FormerBundleID(), strings.Join(left, "; "))
	}
	return step
}

// MigrateStatusLine points Claude Code's status line at the app (command:
// what `usage statusline install` puts there) when it runs the former
// one's, keeping the status line it wraps: one that names the former
// command, or the former app (formerApp: the installer's path to the app it
// replaces, "" for none).
func (a *App) MigrateStatusLine(command, formerApp string) MigrationStep {
	step := MigrationStep{Step: MigrateStepStatusLine}
	formerCommand := product.FormerCommand()
	if formerCommand == "" && formerApp == "" {
		return step
	}
	format, err := ClaudeStatusLine(a)
	if err != nil {
		return step // no Claude Code this app works with: nothing of it to change
	}
	current, err := statusline.Command(format)
	if err != nil {
		step.Problem = err.Error()
		return step
	}
	if !strings.HasSuffix(strings.TrimSpace(current), statusline.Marker) || current == command ||
		!namesFormer(current, formerCommand, formerApp) {
		return step
	}
	was := formerCommand
	if was == "" {
		was = formerApp
	}
	if err := statusline.Install(format, a.Layout.StatusLine(), command); err != nil {
		step.Problem = fmt.Sprintf("Claude Code's status line still runs %s: %v", was, err)
		return step
	}
	step.Did = "Claude Code's status line runs " + command
	return step
}

// namesFormer is whether a command runs the former install: it names the
// former command, or a path in the former app (as given, or resolved).
func namesFormer(command, formerCommand, formerApp string) bool {
	if formerCommand != "" && strings.Contains(command, formerCommand) {
		return true
	}
	if formerApp == "" {
		return false
	}
	// As given or resolved, with either separator (on Windows the status
	// line names it with forward slashes, for Git Bash).
	paths := []string{formerApp}
	if resolved, err := filepath.EvalSymlinks(formerApp); err == nil && resolved != formerApp {
		paths = append(paths, resolved)
	}
	for _, p := range paths {
		p = strings.TrimRight(p, `/\`)
		for _, form := range []string{p + "/", p + `\`, filepath.ToSlash(p) + "/"} {
			if strings.Contains(command, form) {
				return true
			}
		}
	}
	return false
}
