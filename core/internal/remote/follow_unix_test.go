//go:build unix

package remote

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type refused string

func (r refused) Dial() (io.ReadWriteCloser, error) { return nil, errors.New(string(r)) }

func TestASessionSaysWhenSSHRefusedItWithoutAnAgent(t *testing.T) {
	for _, c := range []struct {
		agent, ssh string
		told       bool
	}{
		{"", "me@pi: Permission denied (publickey).", true},
		{"/run/agent.sock", "me@pi: Permission denied (publickey).", false},
		{"", "ssh: connect to host pi port 22: No route to host", false},
		{"", "ssh: connect to host pi port 22: Permission denied", false},
		{"", "bash: line 1: /opt/autono: Permission denied", false},
	} {
		t.Setenv("SSH_AUTH_SOCK", c.agent)
		ctx, cancel := context.WithCancel(context.Background())
		var said Heard
		Follow(ctx, refused(c.ssh), false, func(h Heard) { said = h; cancel() })
		if !strings.Contains(said.Problem, c.ssh) || said.RefusedWithoutAgent != c.told {
			t.Errorf("agent %q, ssh said %q: %+v", c.agent, c.ssh, said)
		}
	}
}
