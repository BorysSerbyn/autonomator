package cli

import (
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/agent"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

// formerSecretStore is where the app kept secrets under its former name
// (tests swap in a memory store).
var formerSecretStore = func() secrets.Store { return secrets.Default(product.FormerBundleID()) }

func newMigrateCmd() *cobra.Command {
	var filesOnly bool
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "Move an install made under the app's former name to this one: its data, secrets, and what Claude Code and Codex run of it",
		Long: "For an app that was renamed: moves the data folder it had under its former name to its own (leaving a " +
			"link at the former path), its secrets from the former name's service to its own (each removed from " +
			"there once it's copied and reads back), and points Claude Code's status line and Claude Code's and " +
			"Codex's MCP server for it at this app. The installer runs it after replacing the former app and its " +
			"login items; running it again does what's left. --files-only moves only the data folder and the " +
			"status line (tests: no secrets store, no claude or codex run).",
		Annotations: map[string]string{annNotReadOnly: "it moves the app's data and secrets"},
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := engine.Migration{From: product.Former.Name, Steps: []engine.MigrationStep{}}
			if product.Former.Command == "" {
				return emit(cmd, out, product.Name+" has no former name: nothing to migrate.")
			}
			// The data folder first: the app then loads from where it is now.
			out.Steps = append(out.Steps, engine.MigrateData())
			a, err := loadApp(cmd)
			if err != nil {
				return err
			}
			if !filesOnly {
				out.Steps = append(out.Steps, engine.MigrateSecrets(formerSecretStore(), secretStore()))
			}
			if command, err := statusLineCommand(a); err == nil {
				out.Steps = append(out.Steps, a.MigrateStatusLine(command))
			}
			if !filesOnly {
				out.Steps = append(out.Steps, migrateClaudeMCP(cmd, a), migrateCodexMCP(cmd, a))
			}
			var lines []string
			for _, s := range out.Steps {
				if s.Did != "" {
					lines = append(lines, s.Step+": "+s.Did)
				}
				if s.Problem != "" {
					lines = append(lines, s.Step+": not done: "+s.Problem)
				}
			}
			if len(lines) == 0 {
				lines = []string{"Nothing left to move from " + product.Former.Name + "."}
			}
			if err := emit(cmd, out, strings.Join(lines, "\n")); err != nil {
				return err
			}
			if out.Problems() {
				return errors.New("some of " + product.Former.Name + "'s install is left (above): `" + product.Command + " migrate` again moves what it can")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&filesOnly, "files-only", false, "only the data folder and Claude Code's status line (tests)")
	jsonFlag(cmd.Flags(), engine.Migration{})
	return cmd
}

// migrateClaudeMCP registers the app's MCP server with Claude Code in place
// of the former name's, when Claude Code has that one.
func migrateClaudeMCP(cmd *cobra.Command, a *engine.App) engine.MigrationStep {
	step := engine.MigrationStep{Step: engine.MigrateStepClaudeMCP}
	path, protocol, err := engine.FindClaudeCode(a)
	if err != nil {
		return step // no Claude Code this app works with
	}
	if _, there, _ := protocol.MCPServer(product.Former.Command); !there {
		return step
	}
	command, err := mcpServeCommand()
	if err == nil {
		_, err = registerClaude(cmd, path, protocol, command)
	}
	if err == nil {
		err = runClaude(cmd.Context(), path, protocol.MCPRemoveArgs(product.Former.Command)...)
	}
	if err != nil {
		step.Problem = "Claude Code still has the " + product.Former.Command + " MCP server: " + err.Error()
		return step
	}
	step.Did = "Claude Code's MCP server " + product.Former.Command + " is now " + product.Command + " (`" + strings.Join(command, " ") + "`)"
	return step
}

// migrateCodexMCP does the same for Codex.
func migrateCodexMCP(cmd *cobra.Command, a *engine.App) engine.MigrationStep {
	step := engine.MigrationStep{Step: engine.MigrateStepCodexMCP}
	path, protocol, err := engine.FindCodex(a)
	if err != nil {
		return step
	}
	defer engine.ForgetCodexMCP()
	ctx := cmd.Context()
	list, err := agent.RunCodex(ctx, path, protocol.MCPListArgs()...)
	if err != nil {
		step.Problem = "couldn't list Codex's MCP servers: " + err.Error()
		return step
	}
	if _, there, err := protocol.MCPServer(list, product.Former.Command); err != nil || !there {
		return step
	}
	command, err := mcpServeCommand()
	if err == nil {
		_, err = registerCodex(cmd, path, protocol, command)
	}
	if err == nil {
		_, err = agent.RunCodex(ctx, path, protocol.MCPRemoveArgs(product.Former.Command)...)
	}
	if err != nil {
		step.Problem = "Codex still has the " + product.Former.Command + " MCP server: " + err.Error()
		return step
	}
	step.Did = "Codex's MCP server " + product.Former.Command + " is now " + product.Command + " (`" + strings.Join(command, " ") + "`)"
	return step
}
