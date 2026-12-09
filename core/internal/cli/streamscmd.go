package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/former"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type StreamInfo struct {
	Name        string                  `json:"name"`
	Remote      string                  `json:"remote,omitempty"`
	RemoteState runstatus.RemoteState   `json:"remoteState,omitempty" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Path        string                  `json:"path"`
	Description string                  `json:"description,omitempty"`
	Mode        former.StreamMode       `json:"mode" jsonschema:"enum=poll,enum=live" desc:"Mode is poll (run every interval: a discrete stream) or live (one\nlong-lived process that prints events as they happen)."`
	Interval    string                  `json:"interval,omitempty" desc:"Interval and Timeout are a poll stream's: how often it runs, and how\nlong one poll may take."`
	Timeout     string                  `json:"timeout,omitempty"`
	Executable  string                  `json:"executable" desc:"Executable is the app's copy, the one that runs; Checksum its SHA-256\n(trust is keyed to it)."`
	Checksum    string                  `json:"checksum,omitempty"`
	Args        []string                `json:"args"`
	Secrets     []ProgramSecret         `json:"secrets"`
	Enabled     bool                    `json:"enabled" desc:"Enabled is false while it's paused."`
	Trusted     bool                    `json:"trusted"`
	Untrusted   string                  `json:"untrusted,omitempty"`
	Hooks       []string                `json:"hooks" desc:"Hooks are the hooks that listen to it; it runs while one of them is\non (and it's trusted and not paused)."`
	LastPollAt  *time.Time              `json:"lastPollAt,omitempty" desc:"LastPollAt is when a poll last worked; StartedAt when a live stream\nlast started; LastEventAt when it last printed a new event."`
	StartedAt   *time.Time              `json:"startedAt,omitempty"`
	LastEventAt *time.Time              `json:"lastEventAt,omitempty"`
	Error       string                  `json:"error,omitempty" desc:"Error is why its last poll failed or a live stream last ended early\n(cleared once it works again, or a permission it needs changes), and\nErrorAt when."`
	ErrorAt     *time.Time              `json:"errorAt,omitempty"`
	Permissions []engine.PermissionNeed `json:"permissions,omitempty" desc:"Permissions are what the OS must allow it, as its file declares, with\nwhat the scheduler last found: it isn't started while one isn't\ngranted. Absent when none."`
	Actions     []string                "json:\"actions,omitempty\" jsonschema:\"enum=turn-on,enum=pause,enum=resume,enum=sign-in,enum=delete\" desc:\"Actions are what this core takes on it now (sign-in: `auth login <name> --kind stream`).\""
	Events      []engine.StreamEvent    `json:"events,omitempty" desc:"Events are the events it declares it prints, in its file's order,\neach with its label and the hooks that act on it. Absent when it\ndeclares none: it may print any type (Hint says so)."`
	Hint        string                  `json:"hint,omitempty" desc:"Hint is a nudge about how it's written that doesn't keep it from\nrunning (it doesn't declare its events): never a problem."`
}

func (w StreamInfo) rowState() rowState {
	return rowState{streamRow, w.Enabled, w.Trusted, !w.Trusted, len(w.Secrets) > 0, false, false}
}

type StreamDetail struct {
	StreamInfo
	Source string `json:"source"`
}

type StreamChange struct {
	Stream  string `json:"stream"`
	Watcher string `json:"watcher" desc:"Watcher is Stream under its former name, for apps from before streams."`
	Path    string `json:"path"`
	Enabled *bool  `json:"enabled,omitempty" desc:"Enabled is whether it may run after the change (absent for deletes)."`
}

func (c StreamChange) MarshalJSON() ([]byte, error) {
	type plain StreamChange
	c.Watcher = c.Stream
	return json.Marshal(plain(c))
}

type StreamTrustOutput struct {
	Stream      string                  `json:"stream"`
	Watcher     string                  `json:"watcher" desc:"Watcher is Stream under its former name, for apps from before streams."`
	Program     ProgramInfo             `json:"program" desc:"Program is what trusting it approves: the executable that runs (by\nchecksum, with its description file), its arguments and secrets."`
	Mode        former.StreamMode       `json:"mode" jsonschema:"enum=poll,enum=live"`
	Events      []engine.StreamEvent    `json:"events,omitempty" desc:"Events are the events it declares it prints, which trusting it\ncovers (absent: it declares none)."`
	Changes     []string                `json:"changes" desc:"Changes since it was last trusted (empty for a first trust)."`
	Trusted     bool                    `json:"trusted"`
	Permissions []engine.PermissionNeed `json:"permissions,omitempty" desc:"Permissions are what the OS must allow it, which trusting it covers,\nwith what the scheduler last found (absent when none)."`
}

func (o StreamTrustOutput) MarshalJSON() ([]byte, error) {
	type plain StreamTrustOutput
	o.Watcher = o.Stream
	return json.Marshal(plain(o))
}

func newStreamsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "streams",
		Short: "Streams: programs the daemon runs to hear about events, for hooks to act on",
		Long: "A stream is a program that prints events as JSON lines, for hooks' triggers to pick from. It's polled " +
			"(mode poll: run every interval, printing what's new since its cursor) or live (one long-lived process " +
			"printing events as they happen). It runs while a hook that's on listens to it. How to write one: `" +
			product.Command + " guide hooks`.",
	}
	cmd.AddCommand(newStreamsListCmd(), newStreamsShowCmd(), newStreamsAddCmd(false), newStreamsAddCmd(true),
		newStreamsDeleteCmd(), newStreamsTrustCmd(), newStreamsPauseCmd(false), newStreamsPauseCmd(true))
	return cmd
}

func formerStreamsCmd() *cobra.Command {
	cmd := newStreamsCmd()
	cmd.Use, cmd.Hidden = "watchers", true
	return cmd
}

func streamInfo(a *engine.App, w streams.Stream) StreamInfo {
	return streamInfos(a, []streams.Stream{w})[0]
}

func streamInfos(a *engine.App, ws []streams.Stream) []StreamInfo {
	hooksOn, states := a.HooksOn(), a.StreamStates()
	out := make([]StreamInfo, 0, len(ws))
	for _, w := range ws {
		out = append(out, streamInfoOf(a, w, hooksOn[w.Name], states[w.Name]))
	}
	return out
}

func streamInfoOf(a *engine.App, w streams.Stream, on []hooks.Hook, ws *streams.StreamState) StreamInfo {
	x, p := engine.StreamItem(w), programInfo(a, w.Program)
	info := StreamInfo{
		Name: w.Name, Path: w.Path, Description: w.Description, Mode: former.StreamMode(w.Mode), Executable: p.Executable, Checksum: p.Checksum,
		Args: p.Args, Secrets: p.Secrets, Hooks: []string{}, Permissions: a.Permissions(x),
	}
	if w.Mode == streams.ModePoll {
		info.Interval, info.Timeout = settings.DurationText(w.Interval), settings.DurationText(w.Timeout)
	}
	info.Enabled, _ = a.Enabled(x)
	if why, err := a.StreamUntrusted(w); err == nil {
		info.Trusted, info.Untrusted = why == "", why
	}
	for _, h := range on {
		info.Hooks = append(info.Hooks, h.Name)
	}
	if w.Declared() {
		info.Events = engine.StreamEvents(w, on)
	}
	info.Hint = engine.StreamHint(w)
	info.Actions = origin{}.actions(info.rowState())
	if ws != nil {
		info.LastPollAt, info.StartedAt, info.LastEventAt = ws.LastPollAt, ws.StartedAt, ws.LastEventAt
		info.Error, info.ErrorAt = ws.Error, ws.ErrorAt
	}
	return info
}

func newStreamsListCmd() *cobra.Command {
	var scope listScope
	cmd := &cobra.Command{
		Use:         "list",
		Short:       "List streams: their mode, trust, the hooks listening and how they last went",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, _ []string) error {
			rows, err := scoped(cmd, a, scope, "streams", func() ([]StreamInfo, error) {
				ws, broken, err := a.Streams()
				if err != nil {
					return nil, err
				}
				warnBroken(cmd, broken)
				return streamInfos(a, ws), nil
			})
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), rows)
			}
			out := cmd.OutOrStdout()
			if len(rows) == 0 {
				fmt.Fprintf(out, "No streams. Add one with `%s streams add <name> --from <folder>/%s` (`%s guide hooks`).\n",
					product.Command, streams.DescriptionFile, product.Command)
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tMODE\tENABLED\tTRUSTED\tHOOKS\tERROR")
			for _, w := range rows {
				hooksText := strings.Join(w.Hooks, ", ")
				if hooksText == "" {
					hooksText = "-"
				}
				fmt.Fprintf(tw, "%s\t%s\t%v\t%v\t%s\t%s\n", rowName(w.Name, w.RemoteState), w.Mode, w.Enabled, w.Trusted, hooksText, oneLine(w.Error, 50))
			}
			return tw.Flush()
		}),
	}
	jsonFlag(cmd.Flags(), []StreamInfo{})
	scope.flags(cmd)
	return cmd
}

func newStreamsShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "show <stream>",
		Short:       "Show a stream: its description file, trust, the hooks listening and how it last went",
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			d, err := remoteOr(cmd, a, args, func() (StreamDetail, error) {
				w, err := a.FindStream(args[0])
				if err != nil {
					return StreamDetail{}, err
				}
				return StreamDetail{StreamInfo: streamInfo(a, w), Source: w.Source}, nil
			})
			if err != nil {
				return err
			}
			if wantsJSON(cmd) {
				return writeJSON(cmd.OutOrStdout(), d)
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "%s (%s)\n  mode      %s\n  enabled   %v\n  trusted   %v\n  hooks     %s\n", d.Name, d.Path, d.Mode,
				d.Enabled, d.Trusted, strings.Join(d.Hooks, ", "))
			for i, e := range d.Events {
				label := "  events    "
				if i > 0 {
					label = "            "
				}
				heard := "no hook"
				if len(e.Hooks) > 0 {
					heard = strings.Join(e.Hooks, ", ")
				}
				fmt.Fprintf(out, "%s%s: %s (%s)\n", label, e.Type, e.Label, heard)
			}
			if d.Error != "" {
				fmt.Fprintf(out, "  error     %s\n", d.Error)
			}
			if d.Hint != "" {
				fmt.Fprintf(out, "  hint      %s\n", d.Hint)
			}
			fmt.Fprintf(out, "\n%s", d.Source)
			return nil
		}),
	}
	jsonFlag(cmd.Flags(), StreamDetail{})
	return forwarded(cmd)
}

func newStreamsAddCmd(update bool) *cobra.Command {
	var from string
	use, short := "add <stream>", "Add a stream from its stream.yaml (its executable beside it); it runs once trusted"
	if update {
		use, short = "update <stream>", "Replace a stream's copy from its stream.yaml; a changed one needs trusting again"
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Long: "--from is the stream's description file, stream.yaml: it and the executable it names are copied into the " +
			"app's streams folder, and that copy is what runs. It runs only once trusted (`" + product.Command +
			" streams trust <stream>`), and only while a hook that's on listens to it. Only you add a stream, from a terminal.",
		Example: "  " + product.Command + " streams add calendar --from ./calendar/stream.yaml",
		Args:    cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			if from == "" || from == "-" {
				return errors.New("a stream is added from its description file's path (--from <path>/" + streams.DescriptionFile + "), in a terminal")
			}
			w, err := a.AddStream(name, from, update)
			if err != nil {
				return err
			}
			enabled, _ := a.Enabled(engine.StreamItem(w))
			out := StreamChange{Stream: name, Path: w.Path, Enabled: &enabled}
			hint := ""
			if h := engine.StreamHint(w); h != "" {
				hint = "\nHint: " + h + "."
			}
			if !update {
				return emit(cmd, out, fmt.Sprintf("Added the stream %s (%s), not trusted: it runs only once you trust it.\n"+
					"Trusting a hook that listens to it trusts it too (%s hooks trust <hook> --resume), or: %s streams trust %s%s",
					name, w.Path, product.Command, product.Command, name, hint))
			}
			text := fmt.Sprintf("Updated the stream %s (%s).", name, w.Path)
			if why, err := a.StreamUntrusted(w); err == nil && why != "" {
				text += " It isn't trusted: " + why
			}
			for _, h := range a.HooksOn()[name] {
				if err := a.CheckOn(h.On); err != nil {
					text += fmt.Sprintf("\nThe hook %s hears nothing: %v.", h.Name, err)
				}
			}
			return emit(cmd, out, text+hint)
		}),
	}
	cmd.Flags().StringVar(&from, "from", "", "the stream's description file, with its executable beside it")
	hideFromMCP(cmd, "from")
	jsonFlag(cmd.Flags(), StreamChange{})
	return cmd
}

func newStreamsDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <stream>",
		Short: "Delete a stream: its copy, settings, trust, secrets and state (the hooks listening to it stay)",
		Args:  cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			name := args[0]
			d, err := a.Delete(engine.GroupStreams, name)
			if err != nil {
				return err
			}
			return emit(cmd, StreamChange{Stream: name, Path: d.Path}, d.Text)
		}),
	}
	jsonFlag(cmd.Flags(), StreamChange{})
	return cmd
}

func newStreamsTrustCmd() *cobra.Command {
	var yes, check bool
	cmd := &cobra.Command{
		Use:   "trust <stream>",
		Short: "Review a stream's executable and secrets, and trust it to run",
		Long: "Shows the executable that runs (its checksum), its arguments and secrets, and what changed since you last " +
			"trusted it, then asks. Another executable or a changed description file takes the trust away. The hooks that " +
			"listen to it need trusting of their own.",
		Args: cobra.ExactArgs(1),
		RunE: withAppForEdit(func(cmd *cobra.Command, a *engine.App, args []string) error {
			w, err := a.FindStream(args[0])
			if err != nil {
				return err
			}
			review, err := a.Review(engine.StreamItem(w))
			if err != nil {
				return err
			}
			info := streamInfo(a, w)
			out := StreamTrustOutput{Stream: w.Name, Mode: former.StreamMode(w.Mode), Changes: append([]string{}, review.Changes...), Events: info.Events,
				Program: *programInfo(a, w.Program), Permissions: info.Permissions, Trusted: review.Trusted}
			if out.Trusted && !check {
				return emit(cmd, out, w.Name+" is already trusted as it is now.")
			}
			if !wantsJSON(cmd) {
				describeStream(cmd, out)
				describePermissions(cmd.OutOrStdout(), out.Permissions)
			}
			if check {
				return emit(cmd, out, "\nNothing trusted (--check only reviews).")
			}
			if err := confirmTrust(cmd, yes, "\nTrust "+w.Name+" to run?"); err != nil {
				return err
			}
			if err := a.TrustWith(w.Name, &review.Approval, nil); err != nil {
				return err
			}
			out.Trusted = true
			return emit(cmd, out, "Trusted "+w.Name+".")
		}),
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "don't ask (after reviewing it)")
	cmd.Flags().BoolVar(&check, "check", false, "only show what it runs and what changed; trust nothing")
	cmd.MarkFlagsMutuallyExclusive("check", "yes")
	cmd.Annotations = map[string]string{annReadOnlyWith: "check"}
	jsonFlag(cmd.Flags(), StreamTrustOutput{})
	return cmd
}

func describeStream(cmd *cobra.Command, out StreamTrustOutput) {
	w := cmd.OutOrStdout()
	p := out.Program
	fmt.Fprintf(w, "%s is a %s stream; trusting it lets it run:\n", out.Stream, out.Mode)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "  executable\t%s\n", p.Executable)
	fmt.Fprintf(tw, "  sha-256\t%s\n", p.Checksum)
	if len(p.Args) > 0 {
		fmt.Fprintf(tw, "  arguments\t%s\n", strings.Join(p.Args, " "))
	}
	for _, s := range p.Secrets {
		fmt.Fprintf(tw, "  secret\t%s (as $%s)\n", s.Name, s.Env)
	}
	for _, e := range out.Events {
		fmt.Fprintf(tw, "  event\t%s: %s\n", e.Type, e.Label)
	}
	_ = tw.Flush()
	if len(out.Changes) > 0 {
		fmt.Fprintf(w, "\nSince you last trusted it, it %s.\n", strings.Join(out.Changes, "; "))
	}
}

func newStreamsPauseCmd(resume bool) *cobra.Command {
	use, short, verb := "pause <stream>", "Stop a stream: its process ends, and it isn't run until resumed", "Paused"
	if resume {
		use, short, verb = "resume <stream>", "Let a paused stream run again", "Resumed"
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Long: "Pausing a stream stops it (the daemon ends its process within about a second) and keeps it " +
			"stopped: the hooks listening to it hear nothing until it's resumed. Its cursor and the events it has seen are kept.",
		Args: cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			w, err := a.FindStream(args[0])
			if err != nil {
				return err
			}
			if err := a.SetEnabled(engine.StreamItem(w), resume); err != nil {
				return err
			}
			return emit(cmd, StreamChange{Stream: w.Name, Path: w.Path, Enabled: &resume}, fmt.Sprintf("%s %s.", verb, w.Name))
		}),
	}
	jsonFlag(cmd.Flags(), StreamChange{})
	return cmd
}
