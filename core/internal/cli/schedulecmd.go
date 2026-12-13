package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/schedule"
)

const scheduleNext = 3

func newScheduleCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "schedule",
		Short: vocabulary.ClockTitle + " schedules in plain words, and a days-and-time picker as cron (for frontends)",
		Long: "A " + vocabulary.ClockNoun + "'s schedule is a cron expression (" + vocabulary.ClockNouns + ".<name>.schedule). describe says what one means " +
			"and when it next runs, and reads it as days and a time when it is one; build turns days and a time " +
			"into one. Neither changes anything: set the result with `settings set`.",
	}
	jsonFlag(cmd.PersistentFlags(), schedule.Info{})
	show := func(cmd *cobra.Command, info schedule.Info) error {
		if wantsJSON(cmd) {
			return writeJSON(cmd.OutOrStdout(), info)
		}
		w := cmd.OutOrStdout()
		fmt.Fprintf(w, "%s\n%s\n", info.Cron, info.Text)
		for _, t := range info.Next {
			fmt.Fprintf(w, "  next %s\n", t.Local().Format("Mon Jan 2 15:04"))
		}
		return nil
	}
	describe := &cobra.Command{
		Use:         "describe <cron>",
		Short:       "Say what a schedule means and when it next runs",
		Example:     "  " + product.Command + " schedule describe '20 9 * * 1-5'",
		Annotations: readOnly(),
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			info, err := schedule.Describe(args[0], time.Now(), scheduleNext)
			if err != nil {
				return err
			}
			return show(cmd, info)
		},
	}
	var days []string
	var at string
	build := &cobra.Command{
		Use:         "build",
		Short:       "Turn days of the week and a time into a schedule",
		Example:     "  " + product.Command + " schedule build --days mon,tue,wed,thu,fri --at 09:20",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			expr, err := schedule.Build(schedule.Picker{Days: days, At: at})
			if err != nil {
				return err
			}
			info, err := schedule.Describe(expr, time.Now(), scheduleNext)
			if err != nil {
				return err
			}
			return show(cmd, info)
		},
	}
	build.Flags().StringSliceVar(&days, "days", nil, "days it runs: "+strings.Join(schedule.Days, ", "))
	build.Flags().StringVar(&at, "at", "", "time of day, HH:MM (24-hour)")
	_ = build.MarkFlagRequired("days")
	_ = build.MarkFlagRequired("at")
	cmd.AddCommand(describe, build)
	return cmd
}
