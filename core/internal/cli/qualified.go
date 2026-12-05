package cli

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const annRemote = "remote"

var namingArgs = []string{"<routine>", "[<routine>]", "<hook>", "<watcher>"}

func onRemotes(cmd *cobra.Command, command string) *cobra.Command {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[annRemote] = command
	return cmd
}

func refuseRemoteNames(root *cobra.Command) {
	for _, c := range root.Commands() {
		refuseRemoteNames(c)
	}
	if _, forwarded := root.Annotations[annRemote]; forwarded || root.RunE == nil || !takesName(root) {
		return
	}
	run := root.RunE
	root.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 {
			if r, local := remote.Split(args[0]); r != "" {
				return doneOnRemote(cmd, r, append([]string{local}, args[1:]...))
			}
		}
		return run(cmd, args)
	}
}

func takesName(c *cobra.Command) bool {
	words := strings.Fields(c.Use)
	return len(words) > 1 && slices.Contains(namingArgs, words[1])
}

func doneOnRemote(cmd *cobra.Command, r string, args []string) error {
	a, err := loadApp(cmd)
	if err != nil {
		return err
	}
	line, err := a.RemoteCommandLine(r, append(strings.Fields(commandKey(cmd)), args...))
	if err != nil {
		return err
	}
	return fmt.Errorf("done on the remote: `%s`", line)
}

type origin struct {
	name  string
	state runstatus.RemoteState
}

func remoteAnswer(cmd *cobra.Command, a *engine.App, args []string, out any) (bool, error) {
	res, o, ok, err := onRemote(cmd, a, args)
	if !ok || err != nil {
		return ok, err
	}
	return true, decodeAnswer(res, o, out)
}

func remoteOr[T any](cmd *cobra.Command, a *engine.App, args []string, local func() (T, error)) (T, error) {
	var out T
	if ok, err := remoteAnswer(cmd, a, args, &out); ok {
		return out, err
	}
	return local()
}

func decodeAnswer(res remote.Response, o origin, out any) error {
	if err := json.Unmarshal(res.Output, out); err != nil {
		return fmt.Errorf("%s: %w", o.name, err)
	}
	qualify(o, out)
	return nil
}

func onRemote(cmd *cobra.Command, a *engine.App, args []string) (remote.Response, origin, bool, error) {
	if len(args) == 0 {
		return remote.Response{}, origin{}, false, nil
	}
	r, name := remote.Split(args[0])
	if r == "" {
		return remote.Response{}, origin{}, false, nil
	}
	res, o, err := forward(cmd, a, r, append([]string{name}, args[1:]...))
	return res, o, true, err
}

func forward(cmd *cobra.Command, a *engine.App, r string, args []string) (remote.Response, origin, error) {
	command := cmd.Annotations[annRemote]
	if command == "" {
		command = commandKey(cmd)
	}
	o := origin{name: r, state: runstatus.RemoteConnected}
	res, err := a.OnRemote(cmd.Context(), r, command, requestArgs(cmd, r, args))
	if err == nil && res.ExitCode != 0 {
		why := remote.Printable(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(res.Error), "Error:")))
		if why == "" {
			why = fmt.Sprintf("%s failed (exit %d)", command, res.ExitCode)
		}
		err = fmt.Errorf("%s: %s", r, why)
	}
	return res, o, err
}

func requestArgs(cmd *cobra.Command, r string, args []string) map[string]any {
	t := (&automatorServer{}).newTool(cmd, commandKey(cmd), "", false, "", "", false)
	out := map[string]any{}
	for i, arg := range t.args {
		if i < len(args) {
			out[arg.prop] = args[i]
		}
	}
	for prop, f := range t.flags {
		if f.Changed && prop != "remote" && prop != "local" {
			out[prop] = flagValue(f, r)
		}
	}
	return out
}

func flagValue(f *pflag.Flag, r string) any {
	if v, ok := f.Value.(pflag.SliceValue); ok {
		return v.GetSlice()
	}
	switch f.Value.Type() {
	case "bool":
		return f.Value.String() == "true"
	case "int", "int64", "int32", "uint":
		n, _ := strconv.ParseInt(f.Value.String(), 10, 64)
		return n
	}
	if theirs, local := remote.Split(f.Value.String()); theirs == r {
		return local
	}
	return f.Value.String()
}

func (o origin) of(s *string) {
	if *s != "" {
		*s = o.name + ":" + *s
	}
}

func (o origin) run(r *runstatus.Run) {
	if r != nil {
		o.of(&r.ID)
	}
}

func (o origin) names(names []string) {
	for i := range names {
		o.of(&names[i])
	}
}

func qualify(o origin, v any) {
	switch v := v.(type) {
	case *RoutineInfo:
		o.of(&v.Name)
		o.run(v.LastRun)
		v.Remote, v.RemoteState = o.name, o.state
	case *RoutineDetail:
		qualify(o, &v.RoutineInfo)
	case *HookInfo:
		o.of(&v.Name)
		o.of(&v.On.Watcher)
		o.run(v.LastRun)
		v.Remote, v.RemoteState = o.name, o.state
	case *HookDetail:
		qualify(o, &v.HookInfo)
		if v.Watcher != nil {
			qualify(o, v.Watcher)
		}
	case *WatcherInfo:
		o.of(&v.Name)
		o.names(v.Hooks)
		v.Remote, v.RemoteState = o.name, o.state
	case *RoutineChange:
		o.of(&v.Routine)
	case *HookChange:
		o.of(&v.Hook)
	case *StopOutput:
		o.of(&v.Routine)
	case *StartOutput:
		o.of(&v.Routine)
	case *RunOutput:
		if v.Started != nil {
			qualify(o, v.Started)
		}
	case *LogsOutput:
		o.of(&v.Name)
		o.names(v.Runs)
	case *history.Entry:
		if v != nil {
			o.of(&v.ID)
			o.of(&v.Routine)
		}
	case **history.Entry:
		qualify(o, *v)
	case *history.Page:
		for i := range v.Runs {
			o.of(&v.Runs[i].ID)
			o.of(&v.Runs[i].Routine)
		}
		o.of(&v.Next)
	}
}

func rowName(name string, state runstatus.RemoteState) string {
	if state != "" && state != runstatus.RemoteConnected {
		return name + " (last seen)"
	}
	return name
}

type listScope struct {
	remote string
	local  bool
}

func (s *listScope) flags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&s.remote, "remote", "", "only this remote's rows (as it last gave them)")
	cmd.Flags().BoolVar(&s.local, "local", false, "only this core's rows, not its remotes'")
	cmd.MarkFlagsMutuallyExclusive("remote", "local")
}

func scoped[T any](cmd *cobra.Command, a *engine.App, s listScope, list string, local func() ([]T, error)) ([]T, error) {
	rows := []T{}
	if s.remote == "" {
		mine, err := local()
		if err != nil {
			return nil, err
		}
		rows = append(rows, mine...)
	} else if _, ok := a.Config.Remotes[s.remote]; !ok {
		return nil, fmt.Errorf("no remote %q", s.remote)
	}
	if s.local {
		return rows, nil
	}
	for _, rr := range a.RemoteRows(list) {
		if s.remote != "" && rr.Remote != s.remote {
			continue
		}
		var theirs []T
		if err := json.Unmarshal(rr.Rows, &theirs); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s's %s: %v\n", rr.Remote, list, err)
			continue
		}
		for i := range theirs {
			qualify(origin{name: rr.Remote, state: rr.State}, &theirs[i])
		}
		rows = append(rows, theirs...)
	}
	return rows, nil
}
