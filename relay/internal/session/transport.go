package session

import (
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

// Transport opens a byte stream to a core's serve.
type Transport interface {
	Dial() (io.ReadWriteCloser, error)
}

// SSH is the transport through the system's ssh, with the relay's own key
// and known_hosts, to a destination whose authorized_keys forces serve --read-only.
type SSH struct {
	Key, KnownHosts, Destination string
}

// Args are ssh's arguments. The command asked for is `true`, which does
// nothing: only the core's forced command can answer with a serve session,
// so a key that isn't restricted is never served by the relay's own asking.
func (s SSH) Args() []string {
	return []string{"-i", s.Key, "-o", "UserKnownHostsFile=" + s.KnownHosts, "-o", "IdentitiesOnly=yes",
		"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=15",
		"--", s.Destination, "true"}
}

// Dial starts ssh.
func (s SSH) Dial() (io.ReadWriteCloser, error) {
	cmd := exec.Command("ssh", s.Args()...)
	p := &process{cmd: cmd, hint: s.hint}
	cmd.Stderr = &p.stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p.Reader, p.WriteCloser = out, in
	return p, nil
}

func (s SSH) hint(stderr string) string {
	if strings.Contains(stderr, "Host key verification failed") {
		return "accept its host key with `ssh -o UserKnownHostsFile=" + ShellWord(s.KnownHosts) + " -o PreferredAuthentications=publickey " + ShellWord(s.Destination) + "`"
	}
	return "run `ssh " + strings.Join(quoted(s.Args()), " ") + "` yourself to see why"
}

// Brief is a problem without the ssh command a hint gives, for the pages:
// the command is the CLI's.
func Brief(problem string) string {
	for _, hint := range []string{"; run `ssh ", "; accept its host key"} {
		if before, _, found := strings.Cut(problem, hint); found {
			return before
		}
	}
	return problem
}

func quoted(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = ShellWord(a)
	}
	return out
}

// ShellWord is s as one word for a POSIX shell.
func ShellWord(s string) string {
	if rest, ok := strings.CutPrefix(s, "~/"); ok {
		return "~/" + ShellWord(rest)
	}
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_./=@:-") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type process struct {
	io.Reader
	io.WriteCloser
	cmd    *exec.Cmd
	hint   func(stderr string) string
	stderr tail
	once   sync.Once
	err    error
}

func (p *process) Close() error {
	p.once.Do(func() {
		_ = p.WriteCloser.Close()
		done := make(chan error, 1)
		go func() { done <- p.cmd.Wait() }()
		select {
		case p.err = <-done:
		case <-time.After(3 * time.Second):
			_ = p.cmd.Process.Kill()
			p.err = <-done
		}
		if p.err != nil {
			last := p.stderr.lastLine()
			if last != "" {
				p.err = fmt.Errorf("%w: %s", p.err, last)
			}
			p.err = fmt.Errorf("%w; %s", p.err, p.hint(last))
		}
	})
	return p.err
}

type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if len(t.buf) > 4096 {
		t.buf = t.buf[len(t.buf)-4096:]
	}
	return len(b), nil
}

func (t *tail) lastLine() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(string(bytes.TrimSpace(t.buf)), "\n")
	return wire.Printable(strings.TrimSpace(lines[len(lines)-1]))
}
