package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func newUpdateProgressCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "progress",
		Short:       "Show what the update installing is doing, or how the latest one ended",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, _ []string) error {
			p, err := own.UpdateProgress(time.Now())
			if err != nil {
				return err
			}
			return emit(cmd, p, describeProgress(p))
		}),
	}
	jsonFlag(cmd.Flags(), engine.UpdateProgress{})
	return cmd
}

func describeProgress(p engine.UpdateProgress) string {
	text := p.Text
	if p.State == "installing" && p.Detail != "" {
		text += "\n  " + p.Detail
	}
	return text
}

var askable = func() bool { return isTerminal(os.Stdin) }

func askFirst(cmd *cobra.Command, own *engine.CommandsOwn) (install bool, err error) {
	if !askable() {
		return false, errors.New("--ask needs a terminal to ask in")
	}
	res, err := own.Update(cmd.Context(), engine.UpdateRequest{Check: true})
	if err != nil {
		return false, err
	}
	out := cmd.OutOrStdout()
	if !res.UpdateAvailable {
		fmt.Fprintln(out, engine.DescribeUpdate(res))
		return false, nil
	}
	if !newPrompt(cmd).Confirm(fmt.Sprintf("%s is available (this is %s). %s\nInstall it now?", res.Latest, res.Current, res.Note), false) {
		fmt.Fprintln(out, "Not updated.")
		return false, nil
	}
	return true, nil
}

func newUpdateCmd() *cobra.Command {
	var check, background, ask bool
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Install the latest release; --check only reports",
		Long: "Asks GitHub for the latest release, and if it's newer than this build, downloads its artifact " +
			"for this platform, verifies it (its checksum; on macOS its notarized Developer ID signature) and " +
			"installs it in place of this app, restarting what's running. When the releases can be read but none " +
			"has a download for this machine, it builds the newest release tag from the source checkout instead " +
			"(update.source-dir); when they can't be read, it says why and stops. A dev build newer than the latest " +
			"release is left alone. " + releasesHelp() + " An app installed by a Homebrew " +
			"formula is updated with brew. `update progress` says what an update installing is doing.",
		Args: cobra.NoArgs,
		RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, _ []string) error {
			if ask && !check {
				if install, err := askFirst(cmd, own); err != nil || !install {
					return err
				}
			}
			res, err := own.Update(cmd.Context(), engine.UpdateRequest{Check: check, Detach: background, Log: cmd.ErrOrStderr()})
			if err != nil {
				return err
			}
			if res.Started {
				return emit(cmd, res, fmt.Sprintf("Installing %s in the background; the app restarts when it's done (`%s update progress` follows it; log: %s).",
					res.Latest, product.Command, own.Layout.UpdateLog()))
			}
			return emit(cmd, res, engine.DescribeUpdate(res))
		}),
	}
	cmd.Flags().BoolVar(&check, "check", false, "only report whether a newer release exists")
	cmd.Flags().BoolVar(&background, "detach", false, "install in the background and return at once; the result comes as a notification (frontends)")
	cmd.Flags().BoolVar(&ask, "ask", false, "say what's available and ask in the terminal before installing it (frontends that can't ask themselves)")
	jsonFlag(cmd.Flags(), engine.UpdateOutput{})
	cmd.AddCommand(newUpdateProgressCmd(), newUpdateStatusCmd(), newUpdateNotesCmd(), newUpdateInstalledCmd())
	return cmd
}

func newUpdateInstalledCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "installed <version it replaced>",
		Short:  "Record that this version was installed in place of another, as an update does (the installer runs it)",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: withCommandsOwn(func(_ *cobra.Command, own *engine.CommandsOwn, args []string) error {
			return own.RecordUpdate(args[0])
		}),
	}
}

func releasesHelp() string {
	if product.PublicReleases {
		return "The releases are public: they're read from GitHub with no sign-in."
	}
	return "The releases are private, so they're read with a GitHub sign-in: GH_TOKEN, or an account `gh` is " +
		"signed in to that can read them (the active one first, then the others)."
}

func newUpdateStatusCmd() *cobra.Command {
	var watch bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show where updates stand: this version, the latest release, and automatic updates",
		Long: "This version, whether automatic updates are on (the " + engine.AutoUpdateSetting + " setting) and apply " +
			"to this install, when the daemon last checked for a newer release and what it found, why that release " +
			"isn't installing by itself yet, and whether an update is installing. It asks GitHub nothing: `update " +
			"--check` does, and the daemon does every hour. --watch prints it again, one JSON line each time it changes, until " +
			"stopped: through an update's restart of the daemon too, and an error instead while the daemon is down otherwise.",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, client *engine.Client, _ []string) error {
			if watch {
				return eachOnALine(cmd.Context(), cmd.OutOrStdout(), func(ctx context.Context, say func(any)) error {
					return client.WatchUpdateStatus(ctx, sayUnlessDown(say, views.Update))
				})
			}
			facts, err := client.UpdateStatus()
			if err != nil {
				return err
			}
			st := views.Update(facts)
			return emit(cmd, st, describeStatus(st))
		}),
	}
	watchFlag(cmd, &watch)
	jsonFlag(cmd.Flags(), views.UpdateStatus{})
	return cmd
}

func describeStatus(st views.UpdateStatus) string {
	lines := []string{"This is " + st.Current + "."}
	switch {
	case st.Progress.State == "installing":
		lines = append(lines, st.Progress.Text+" (`"+product.Command+" update progress` follows it).")
	case st.UpdateAvailable:
		lines = append(lines, st.Latest+" is available.")
	case st.Latest != "":
		lines = append(lines, "Up to date (latest release "+st.Latest+").")
	}
	auto := "Automatic updates are off (" + st.Setting + ")."
	if st.Automatic {
		auto = "Automatic updates are on."
	}
	lines = append(lines, auto)
	if st.Automatic && st.AutomaticBlocked != "" {
		lines = append(lines, "They don't apply here: "+st.AutomaticBlocked+".")
	}
	if st.Waiting != "" {
		lines = append(lines, st.Waiting+".")
	}
	if st.CheckedAt != nil {
		checked := "Last checked " + st.CheckedAt.Local().Format("Jan 2 15:04")
		if st.CheckError != "" {
			checked += ", which failed: " + st.CheckError
		}
		lines = append(lines, checked+".")
	}
	return strings.Join(lines, "\n")
}

type NotesOutput struct {
	Tag         string     `json:"tag"`
	Notes       string     `json:"notes" desc:"Notes are the release's notes as written on GitHub, in Markdown;\nempty when it has none."`
	URL         string     `json:"url,omitempty" desc:"URL is the release's page on GitHub."`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
}

func newUpdateNotesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "notes [<release>]",
		Short: "Show a release's notes (this version's by default)",
		Long: "The release's notes, as its GitHub release has them (Markdown), read from GitHub at most once a day: " +
			"this version's, or the release named (v1.2.0). A development build has none.",
		Annotations: readOnly(),
		Args:        cobra.MaximumNArgs(1),
		RunE: withCommandsOwn(func(cmd *cobra.Command, own *engine.CommandsOwn, args []string) error {
			tag := ""
			if len(args) == 1 {
				tag = args[0]
			}
			n, err := own.ReleaseNotes(cmd.Context(), tag)
			if err != nil {
				return err
			}
			out := NotesOutput{Tag: n.Tag, Notes: n.Body, URL: n.URL, PublishedAt: n.PublishedAt}
			text := n.Body
			if text == "" {
				text = n.Tag + " has no notes."
			}
			return emit(cmd, out, text)
		}),
	}
	jsonFlag(cmd.Flags(), NotesOutput{})
	return cmd
}
