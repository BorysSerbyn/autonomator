package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

// StopOutput is `stop --json`: how the stopped run ended.
type StopOutput struct {
	Routine string            `json:"routine"`
	Outcome runstatus.Outcome `json:"outcome"`
	Reason  string            `json:"reason,omitempty"`
}

// stopWait is how long `stop` waits for the run to end.
const stopWait = time.Minute

func newStopCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stop <routine>",
		Short: "Stop a routine's run in progress (or waiting for its turn), or its catch-up; it's recorded as stopped",
		Long: "Asks the run to stop, whichever process runs it (the scheduler, a terminal, a frontend), and waits " +
			"for it to end. A stopped run is recorded as stopped, not as a failure. A catch-up (`catch-up`) is stopped as a " +
			"whole: its run ends, and the gaps it didn't run stay gaps.",
		Annotations: map[string]string{annNotReadOnly: "it stops runs"},
		Args:        cobra.ExactArgs(1),
		RunE: withApp(func(cmd *cobra.Command, a *engine.App, args []string) error {
			out, err := remoteOr(cmd, a, args, func() (StopOutput, error) { return stop(cmd, a, args[0]) })
			if err != nil {
				return err
			}
			return emit(cmd, out, fmt.Sprintf("%s: %s", out.Routine, out.Outcome))
		}),
	}
	jsonFlag(cmd.Flags(), StopOutput{})
	return forwarded(cmd)
}

func stop(cmd *cobra.Command, a *engine.App, name string) (StopOutput, error) {
	// A catch-up's runs aren't its last run: it's stopped as a whole.
	running := func() bool { return inProgress(a, name) }
	catchUp := !running() && a.CatchingUp(name)
	if catchUp {
		running = func() bool { return a.CatchingUp(name) }
	} else if !running() {
		return StopOutput{}, fmt.Errorf("%s isn't running", name)
	}
	if err := a.RequestStop(name); err != nil {
		return StopOutput{}, err
	}
	deadline := time.Now().Add(stopWait)
	for running() {
		if time.Now().After(deadline) {
			a.CancelStop(name)
			return StopOutput{}, errors.New("asked the run to stop, but it hasn't ended; if its process is gone, the scheduler marks it interrupted when it next starts")
		}
		select {
		case <-cmd.Context().Done():
			return StopOutput{}, cmd.Context().Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	out := StopOutput{Routine: name}
	if catchUp {
		out.Outcome, out.Reason = runstatus.OutcomeStopped, "its catch-up stopped; the gaps it didn't run stay gaps"
	} else if run := lastRun(a, name); run != nil {
		out.Outcome, out.Reason = run.Outcome, run.Reason
	}
	return out, nil
}

func lastRun(a *engine.App, name string) *runstatus.Run {
	s, _ := runstatus.Load(a.Layout.RunStatus())
	return s.LastRun(name)
}

func inProgress(a *engine.App, name string) bool {
	run := lastRun(a, name)
	return run != nil && (run.Outcome == runstatus.OutcomeRunning || run.Outcome == runstatus.OutcomeQueued)
}
