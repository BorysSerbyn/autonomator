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

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

const annRemote = "remote"

var namingArgs = []string{"<" + edge.ClockNoun + ">", "[<" + edge.ClockNoun + ">]", "<" + edge.Noun + ">", "[<" + edge.Noun + ">]", "<stream>"}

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
	l, err := layoutOf(cmd)
	if err != nil {
		return err
	}
	command, err := engine.NewClient(l).RemoteCommand(r)
	if err != nil {
		return err
	}
	words := append(append([]string{command}, strings.Fields(commandKey(cmd))...), args...)
	visitSet(cmd, func(f *pflag.Flag) { words = append(words, flagWords(f)...) })
	for i, w := range words {
		words[i] = serve.ShellWord(w)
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

type origin struct {
	engine.Followed
	served []string
}

func originOf(cmd *cobra.Command, f engine.Followed, readOnly bool) origin {
	return origin{Followed: f, served: servedKeys(cmd.Root(), readOnly)}
}

func remoteOr[T any](cmd *cobra.Command, client *engine.Client, args []string, local func() (T, error)) (T, error) {
	var out T
	if _, ok, err := remoteAnswer(cmd, client, args, commandKey(cmd), nil, &out); ok {
		return out, err
	}
	return local()
}

func remoteAnswer(cmd *cobra.Command, client *engine.Client, args []string, command string, extra map[string]any, out any) (serve.Response, bool, error) {
	if len(args) == 0 {
		return serve.Response{}, false, nil
	}
	r, name := remote.Split(args[0])
	if r == "" {
		return serve.Response{}, false, nil
	}
	res, err := forward(cmd, client, r, command, append([]string{name}, args[1:]...), extra)
	if err == nil {
		err = decodeAnswer(cmd, client, res, r, out)
	}
	return res, true, err
}

func decodeAnswer(cmd *cobra.Command, client *engine.Client, res serve.Response, r string, out any) error {
	if err := json.Unmarshal(res.Output, out); err != nil {
		return fmt.Errorf("%s: %w", r, err)
	}
	f := client.FollowedOne(r)
	readOnly := f.ReadOnly() || f.State == runstatus.RemoteUnknown
	f.State = runstatus.RemoteConnected
	qualify(originOf(cmd, f, readOnly), out)
	return nil
}

func forward(cmd *cobra.Command, client *engine.Client, r, command string, args []string, extra map[string]any) (serve.Response, error) {
	req, err := requestArgs(cmd, r, command, args)
	if err != nil {
		return serve.Response{}, err
	}
	maps.Copy(req, extra)
	res, err := client.OnRemote(cmd.Context(), r, command, req)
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
	t := newTool(target, false)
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
		case slices.Contains(localFlags, f.Name), hiddenFromTools(f):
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
	*s = remote.Join(o.Name, *s)
}

func (o origin) Of(s *string) { o.of(s) }

func (o origin) From() (string, runstatus.RemoteState) { return o.Name, o.State }

func (o origin) Standing(r *runstatus.Entry) {
	r.Running = r.Running && o.State == runstatus.RemoteConnected
}

func (o origin) Actions(name string, actions views.Actions) views.Actions {
	return o.actions(name, actions)
}

type qualifier interface{ qualify(o origin) }

func qualify(o origin, v any) {
	switch v := v.(type) {
	case qualifier:
		v.qualify(o)
	case interface{ Qualify(views.Origin) }:
		v.Qualify(o)
	case interface{ Qualify(engine.Origin) }:
		v.Qualify(o)
	case interface{ Qualify(func(*string)) }:
		v.Qualify(o.of)
	case interface{ Qualify(remote string) }:
		v.Qualify(o.Name)
	}
}

type listScope struct {
	remote string
	local  bool
}

func (s *listScope) flags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&s.remote, "remote", "", "only this remote's rows (as it last gave them)")
	cmd.Flags().BoolVar(&s.local, "local", false, "only this core's rows, not its remotes'")
	cmd.MarkFlagsMutuallyExclusive("remote", "local")
	keepFromMCP(cmd, "remote")
	keepFromMCP(cmd, "local")
}

func (s listScope) sources(client *engine.Client) ([]string, error) {
	switch {
	case s.local:
		return []string{""}, nil
	case s.remote != "":
		return []string{s.remote}, nil
	}
	remotes, err := client.RemoteNames()
	return append([]string{""}, remotes...), err
}

func scoped[T any](cmd *cobra.Command, client *engine.Client, s listScope, list string, local func() ([]T, error)) ([]T, error) {
	rows := []T{}
	if s.remote == "" {
		mine, err := local()
		if err != nil {
			return nil, err
		}
		rows = append(rows, mine...)
	}
	if s.local {
		return rows, nil
	}
	followed, err := client.Followed()
	if err != nil {
		return nil, err
	}
	if s.remote != "" && !slices.ContainsFunc(followed, func(f engine.Followed) bool { return f.Name == s.remote }) {
		return nil, fmt.Errorf("no remote %q", s.remote)
	}
	for _, f := range followed {
		if s.remote != "" && f.Name != s.remote || f.Rows[list] == nil {
			continue
		}
		var theirs []T
		if err := json.Unmarshal(f.Rows[list], &theirs); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s's %s: %v\n", f.Name, list, err)
			continue
		}
		for i := range theirs {
			qualify(originOf(cmd, f, f.ReadOnly()), &theirs[i])
		}
		rows = append(rows, theirs...)
	}
	return rows, nil
}

func (o origin) gaps(gaps []runstatus.Gap) {
	for i := range gaps {
		o.of(&gaps[i].Run)
	}
}
