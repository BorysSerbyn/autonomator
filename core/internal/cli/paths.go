package cli

import (
	"fmt"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type PathsOutput struct {
	Config        string `json:"config"`
	Data          string `json:"data"`
	Routines      string `json:"routines"`
	Programs      string `json:"programs,omitempty" desc:"Programs is the programs folder: the app's copies of the programs added."`
	Hooks         string `json:"hooks,omitempty" desc:"Hooks and Watchers are the hooks' and watchers' folders: the app's\ncopies of those added."`
	Watchers      string `json:"watchers,omitempty"`
	RunStatus     string `json:"runStatus"`
	History       string `json:"history"`
	Notifications string `json:"notifications" desc:"Notifications is the app's own notifications file."`
	MCPChanges    string "json:\"mcpChanges\" desc:\"MCPChanges logs every side-effecting call made through `mcp serve`.\""
	FrontendLog   string `json:"frontendLog" desc:"FrontendLog is the log a frontend keeps there, if it keeps one: the\nLinux tray writes its own, and its windows', to it."`
	Templates     string `json:"templates,omitempty" desc:"Templates is where the app's templates are (empty if unknown)."`
}

func pathsOf(l engine.Layout) PathsOutput {
	p := PathsOutput{
		Config: l.Config(), Data: l.Data(), Routines: l.Routines(), Programs: l.Programs(), Hooks: l.Hooks(), Watchers: l.Watchers(), RunStatus: l.RunStatus(),
		History: l.History(), Notifications: l.Notifications(), MCPChanges: l.MCPChanges(),
		FrontendLog: l.FrontendLog(),
	}
	p.Templates, _ = product.Templates()
	return p
}

func newPathsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "paths",
		Annotations: readOnly(),
		Short:       "Show where the app keeps its config, routines, programs, hooks, run status and history",
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			p := pathsOf(a.Layout)
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), p)
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			for _, row := range [][2]string{
				{"config", p.Config}, {"data", p.Data}, {"routines", p.Routines}, {"programs", p.Programs}, {"hooks", p.Hooks}, {"watchers", p.Watchers},
				{"run status", p.RunStatus}, {"history", p.History}, {"notifications", p.Notifications}, {"mcp changes", p.MCPChanges},
				{"frontend log", p.FrontendLog},
				{"templates", orDash(p.Templates)},
			} {
				fmt.Fprintf(tw, "%s\t%s\n", row[0], row[1])
			}
			return tw.Flush()
		}),
	}
	jsonFlag(cmd.Flags(), PathsOutput{})
	return cmd
}
