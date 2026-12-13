package cli

import (
	"fmt"
	"text/tabwriter"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type PathsOutput struct {
	Config        string          `json:"config"`
	Data          string          `json:"data"`
	Automations   string          `json:"automations" desc:"Automations and Streams are the folders of the app's copy of what was\nadded: a prompt in its prompts folder, a program in its programs folder."`
	Streams       string          `json:"streams,omitempty"`
	RunStatus     string          `json:"runStatus"`
	History       string          `json:"history"`
	Notifications string          `json:"notifications" desc:"Notifications is the app's own notifications file."`
	MCPChanges    string          "json:\"mcpChanges\" desc:\"MCPChanges logs every side-effecting call made through `mcp serve`.\""
	FrontendLog   string          `json:"frontendLog" desc:"FrontendLog is the log a frontend keeps there, if it keeps one: the\nLinux tray writes its own, and its windows', to it."`
	Templates     string          `json:"templates,omitempty" desc:"Templates is where the app's templates are (empty if unknown)."`
	Sections      []views.Section `json:"sections" desc:"Sections are the app's lists' fixed words, one per section."`
}

func pathsOf(l engine.Layout) PathsOutput {
	p := PathsOutput{
		Config: l.Config(), Data: l.Data(), Automations: l.Automations(), Streams: l.Streams(), RunStatus: l.RunStatus(),
		History: l.History(), Notifications: l.Notifications(), MCPChanges: l.MCPChanges(),
		FrontendLog: l.FrontendLog(), Sections: views.Sections(),
	}
	p.Templates, _ = product.Templates()
	return p
}

func newPathsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "paths",
		Annotations: readOnly(),
		Short:       "Show where the app keeps its config, " + edge.Tree + ", streams, run status and history",
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			p := pathsOf(a.Layout)
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), p)
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			for _, row := range [][2]string{
				{"config", p.Config}, {"data", p.Data}, {edge.Tree, p.Automations}, {"streams", p.Streams},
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
