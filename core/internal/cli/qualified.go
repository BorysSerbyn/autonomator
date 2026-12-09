package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const annRemote = "remote"

var namingArgs = []string{"<routine>", "[<routine>]", "<hook>", "<stream>"}

var localFlags = []string{"json", "remote", "local"}

func forwarded(cmd *cobra.Command) *cobra.Command {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[annRemote] = "true"
	return cmd
}

func refuseRemoteNames(root *cobra.Command) {
	for _, c := range root.Commands() {
		refuseRemoteNames(c)
	}
	if root.Annotations[annRemote] != "" || root.RunE == nil || !takesName(root) {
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
	rc, ok := a.Config.Remotes[r]
	if !ok {
		return fmt.Errorf("no remote %q", r)
	}
	words := append(append([]string{rc.Command}, strings.Fields(commandKey(cmd))...), args...)
	visitSet(cmd, func(f *pflag.Flag) { words = append(words, flagWords(f)...) })
	for i, w := range words {
		words[i] = remote.ShellWord(w)
	}
	return fmt.Errorf("done on the remote, on %s: `%s`", r, strings.Join(words, " "))
}

func visitSet(cmd *cobra.Command, fn func(*pflag.Flag)) {
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if cmd.InheritedFlags().Lookup(f.Name) == nil {
			fn(f)
		}
	})
}

func flagWords(f *pflag.Flag) []string {
	if v, ok := f.Value.(pflag.SliceValue); ok {
		var out []string
		for _, e := range v.GetSlice() {
			out = append(out, "--"+f.Name+"="+e)
		}
		return out
	}
	if f.Value.Type() == "bool" && f.Value.String() == "true" {
		return []string{"--" + f.Name}
	}
	return []string{"--" + f.Name + "=" + f.Value.String()}
}

type origin struct{ engine.RemoteView }

type rowKind int

const (
	routineRow rowKind = iota
	hookRow
	streamRow
)

type rowState struct {
	kind                            rowKind
	enabled, trusted, turnOn, login bool
	gaps, catchingUp                bool
}

type rowAction struct {
	name     string
	commands [3]string
	toggle   bool
}

var rowActions = []rowAction{
	{"run", [3]string{"start", "", ""}, false},
	{"dry-run", [3]string{"run", "", ""}, false},
	{"stop", [3]string{"stop", "stop", ""}, false},
	{"turn-on", [3]string{"routines trust", "hooks trust", "streams trust"}, true},
	{"pause", [3]string{"routines pause", "hooks pause", "streams pause"}, true},
	{"resume", [3]string{"routines resume", "hooks resume", "streams resume"}, true},
	{"logs", [3]string{"routines logs", "hooks logs", ""}, false},
	{"report", [3]string{"routines report", "hooks report", ""}, false},
	{"fire", [3]string{"", "hooks fire", ""}, false},
	{"fire-dry-run", [3]string{"", "hooks fire", ""}, false},
	{"sign-in", [3]string{"auth login", "auth login", "auth login"}, false},
	{"catch-up", [3]string{"routines catch-up", "hooks catch-up", ""}, false},
	{"dismiss", [3]string{"routines dismiss", "hooks dismiss", ""}, false},
	{"edit", [3]string{"routines update", "hooks update", ""}, false},
	{"delete", [3]string{"routines delete", "hooks delete", "streams delete"}, false},
}

func (o origin) toggle(r rowState) string {
	switch {
	case o.Remote == "" && r.turnOn:
		return "turn-on"
	case r.enabled:
		return "pause"
	case o.Remote == "" || r.trusted:
		return "resume"
	}
	return ""
}

func (o origin) actions(r rowState) []string {
	var out []string
	for _, ra := range rowActions {
		command := ra.commands[r.kind]
		if command != "" && (!ra.toggle || ra.name == o.toggle(r)) && (ra.name != "sign-in" || r.login) && (ra.name != "dismiss" || r.gaps) &&
			(ra.name != "catch-up" || r.gaps && !r.catchingUp) &&
			(o.Remote == "" || o.State == runstatus.RemoteConnected && slices.Contains(remote.Commands(o.ReadOnly), command)) {
			out = append(out, ra.name)
		}
	}
	return out
}

func remoteOr[T any](cmd *cobra.Command, a *engine.App, args []string, local func() (T, error)) (T, error) {
	var out T
	if _, ok, err := remoteAnswer(cmd, a, args, commandKey(cmd), nil, &out); ok {
		return out, err
	}
	return local()
}

func remoteAnswer(cmd *cobra.Command, a *engine.App, args []string, command string, extra map[string]any, out any) (remote.Response, bool, error) {
	if len(args) == 0 {
		return remote.Response{}, false, nil
	}
	r, name := remote.Split(args[0])
	if r == "" {
		return remote.Response{}, false, nil
	}
	res, err := forward(cmd, a, r, command, append([]string{name}, args[1:]...), extra)
	if err == nil {
		err = decodeAnswer(a, res, r, out)
	}
	return res, true, err
}

func decodeAnswer(a *engine.App, res remote.Response, r string, out any) error {
	if err := json.Unmarshal(res.Output, out); err != nil {
		return fmt.Errorf("%s: %w", r, err)
	}
	o := origin{a.RemoteView(r)}
	o.ReadOnly = o.ReadOnly || o.State == runstatus.RemoteUnknown
	o.State, o.Status = runstatus.RemoteConnected, nil
	qualify(o, out)
	return nil
}

func forward(cmd *cobra.Command, a *engine.App, r, command string, args []string, extra map[string]any) (remote.Response, error) {
	req, err := requestArgs(cmd, r, command, args)
	if err != nil {
		return remote.Response{}, err
	}
	maps.Copy(req, extra)
	res, err := a.OnRemote(cmd.Context(), r, command, req)
	if err != nil {
		return res, err
	}
	if err := res.Err(); err != nil {
		return res, failedOn(r, args, err)
	}
	return res, nil
}

func failedOn(r string, args []string, err error) error {
	why := err.Error()
	if len(args) > 0 && args[0] != "" {
		name := regexp.MustCompile(`(^|[^\w:/-])` + regexp.QuoteMeta(args[0]) + `($|[^\w/-])`)
		if q := name.ReplaceAllString(why, "${1}"+r+":"+args[0]+"${2}"); q != why {
			return errors.New(q)
		}
	}
	return fmt.Errorf("%s: %s", r, why)
}

func requestArgs(cmd *cobra.Command, r, command string, args []string) (map[string]any, error) {
	target, _, err := cmd.Root().Find(strings.Fields(command))
	if err != nil || commandKey(target) != command {
		return nil, fmt.Errorf("no command %q", command)
	}
	t := servedTool(target)
	out := map[string]any{}
	for i, arg := range t.args {
		if i < len(args) {
			out[arg.prop] = args[i]
		}
	}
	var refused error
	visitSet(cmd, func(f *pflag.Flag) {
		prop := toolName(f.Name)
		switch {
		case slices.Contains(localFlags, f.Name), hiddenFromMCP(f), slices.Contains(t.forced, "--"+f.Name):
		case t.flags[prop] == nil:
			refused = fmt.Errorf("--%s doesn't go to a remote's %s", f.Name, command)
		case f.Name == "before":
			theirs, local := remote.Split(f.Value.String())
			if theirs != "" && theirs != r {
				refused = fmt.Errorf("--before %s is on %s, not on %s", f.Value.String(), theirs, r)
			}
			out[prop] = local
		default:
			out[prop] = flagValue(f)
		}
	})
	return out, refused
}

func flagValue(f *pflag.Flag) any {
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
	return f.Value.String()
}

func (o origin) of(s *string) {
	*s = remote.Join(o.Remote, *s)
}

func (o origin) run(r *runstatus.Run) {
	if r != nil {
		o.of(&r.ID)
	}
}

func (o origin) gaps(gaps []runstatus.Gap) {
	for i := range gaps {
		o.of(&gaps[i].Run)
	}
}

func (o origin) names(names []string) {
	for i := range names {
		o.of(&names[i])
	}
}

func (o origin) needs(needs []engine.PermissionNeed) {
	for _, n := range needs {
		for i := range n.By {
			if n.By[i].Kind != "plugin" {
				o.of(&n.By[i].Name)
			}
		}
	}
}

func (o origin) standing(name string, health *runstatus.Health, summary *string, running *bool) {
	if e := o.Status.Entry(name); e.Name != "" {
		*health, *summary, *running = e.Health, e.Summary, e.Running
	}
	*running = *running && o.State == runstatus.RemoteConnected
}

func qualify(o origin, v any) {
	switch v := v.(type) {
	case *RoutineInfo:
		o.standing(v.Name, &v.Health, &v.Summary, &v.Running)
		o.of(&v.Name)
		o.run(v.LastRun)
		o.needs(v.Permissions)
		v.Path, v.Folder = "", ""
		v.Remote, v.RemoteState, v.Actions = o.Remote, o.State, o.actions(v.rowState())
	case *RoutineDetail:
		qualify(o, &v.RoutineInfo)
		o.gaps(v.GapList)
	case *HookInfo:
		o.standing(v.Name, &v.Health, &v.Summary, &v.Running)
		o.of(&v.Name)
		o.of(&v.On.Stream)
		o.run(v.LastRun)
		o.needs(v.Permissions)
		v.Path, v.Folder = "", ""
		v.Remote, v.RemoteState, v.Actions = o.Remote, o.State, o.actions(v.rowState())
	case *HookDetail:
		qualify(o, &v.HookInfo)
		o.gaps(v.GapList)
		if v.Stream != nil {
			qualify(o, v.Stream)
		}
	case *StreamInfo:
		o.of(&v.Name)
		v.Mode = streams.CurrentMode(v.Mode)
		v.Path = ""
		o.names(v.Hooks)
		for i := range v.Events {
			o.names(v.Events[i].Hooks)
		}
		o.needs(v.Permissions)
		v.Remote, v.RemoteState, v.Actions = o.Remote, o.State, o.actions(v.rowState())
	case *StreamDetail:
		qualify(o, &v.StreamInfo)
	case *CatchUpOutput:
		o.of(&v.Routine)
		o.gaps(v.Gaps)
		v.Log = ""
	case *Dismissed:
		o.of(&v.Routine)
		o.gaps(v.Dismissed)
	case *RoutineChange:
		o.of(&v.Routine)
		v.Path = ""
	case *HookChange:
		o.of(&v.Hook)
		v.Path = ""
	case *StopOutput:
		o.of(&v.Routine)
	case *StartOutput:
		o.of(&v.Routine)
		v.Log = ""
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
			v.Folder = ""
		}
	case **history.Entry:
		qualify(o, *v)
	case *ClickOutput:
		o.of(&v.Notification)
		o.of(&v.Routine)
		o.of(&v.Run)
		o.of(&v.Stream)
	case *AckOutput:
		for i := range v.Acknowledged {
			qualify(o, &v.Acknowledged[i])
		}
	case *notifications.Notification:
		*v = engine.Qualified(o.Remote, *v)
	case *history.RunsPage:
		for i := range v.Runs {
			o.of(&v.Runs[i].ID)
			o.of(&v.Runs[i].Routine)
			v.Runs[i].Folder = ""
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

func (s listScope) sources(a *engine.App) []string {
	switch {
	case s.local:
		return []string{""}
	case s.remote != "":
		return []string{s.remote}
	}
	return append([]string{""}, slices.Sorted(maps.Keys(a.Config.Remotes))...)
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
			qualify(origin{rr.RemoteView}, &theirs[i])
		}
		rows = append(rows, theirs...)
	}
	return rows, nil
}
