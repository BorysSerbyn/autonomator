package session

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/serve"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

type SSH struct {
	Key, KnownHosts, Destination string
}

func (s SSH) Args() []string {
	return []string{"-i", s.Key, "-o", "UserKnownHostsFile=" + s.KnownHosts, "-o", "IdentitiesOnly=yes",
		"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=15",
		"--", s.Destination, "true"}
}

func (s SSH) Dial() (io.ReadWriteCloser, error) {
	return serve.Command{Path: "ssh", Args: s.Args(), Hint: s.hint}.Dial()
}

func (s SSH) hint(stderr string) string {
	if strings.Contains(stderr, "Host key verification failed") {
		return "accept its host key with `ssh -o UserKnownHostsFile=" + serve.ShellWord(s.KnownHosts) + " -o PreferredAuthentications=publickey " + serve.ShellWord(s.Destination) + "`"
	}
	return "run `ssh " + strings.Join(quoted(s.Args()), " ") + "` yourself to see why"
}

func quoted(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = serve.ShellWord(a)
	}
	return out
}

func Brief(problem string) string {
	for _, hint := range []string{"; run `ssh ", "; accept its host key"} {
		if before, _, found := strings.Cut(problem, hint); found {
			return before
		}
	}
	return problem
}

const notReadOnly = "its key for the relay isn't restricted to `serve --read-only`: its authorized_keys line must force it"

func NotReadOnly(err error) error {
	var incompatible *serve.IncompatibleError
	if errors.As(err, &incompatible) && incompatible.Reason == notReadOnly {
		return incompatible
	}
	return nil
}

func ReadOnly(h serve.Hello) error {
	switch {
	case h.OS == "windows":
		return &serve.IncompatibleError{Theirs: &h, Reason: "it runs on Windows, which can't be a remote"}
	case !h.ReadOnlyKey:
		return &serve.IncompatibleError{Theirs: &h, Reason: notReadOnly}
	}
	return nil
}

type forced struct{ serve.Transport }

func (f forced) Dial() (io.ReadWriteCloser, error) {
	s, err := f.Transport.Dial()
	if err != nil {
		return nil, err
	}
	return &unforced{ReadWriteCloser: s}, nil
}

type unforced struct {
	io.ReadWriteCloser
	read bool
}

func (u *unforced) Read(b []byte) (int, error) {
	n, err := u.ReadWriteCloser.Read(b)
	if errors.Is(err, io.EOF) && !u.read && n == 0 {
		return 0, &serve.IncompatibleError{Reason: notReadOnly}
	}
	u.read = u.read || n > 0
	return n, err
}

func Dial(ctx context.Context, t serve.Transport) (*wire.Client, error) {
	return serve.Dial[wire.RunStatus, wire.Notification](ctx, forced{t}, ReadOnly)
}

func NewLink(t serve.Transport, onState func(wire.LinkState), onMessage func(wire.Message)) *serve.Link[wire.RunStatus, wire.Notification] {
	return serve.NewLink(forced{t}, ReadOnly, onState, onMessage)
}

func Ask(ctx context.Context, c *wire.Client, command string, args map[string]any, out any) error {
	res, err := c.Do(ctx, command, args)
	if err == nil {
		err = res.Err()
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(res.Output, out)
}
