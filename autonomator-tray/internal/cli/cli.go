package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

var Timeout = 2 * time.Minute

type CLI struct {
	Path    string
	Command string
	limit   time.Duration
}

type Failure struct{ Message string }

func (f *Failure) Error() string { return f.Message }

func (c CLI) exec(limit time.Duration, args []string) ([]byte, error) {
	ctx, cancel := context.Background(), context.CancelFunc(func() {})
	if limit > 0 {
		ctx, cancel = context.WithTimeout(ctx, limit)
	}
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Path, args...)
	noWindow(cmd)
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, &Failure{Message: fmt.Sprintf("%s %s didn't answer in %s", c.Command, strings.Join(args, " "), limit)}
		}
		if _, ok := err.(*exec.ExitError); !ok {
			return nil, &Failure{Message: "couldn't start " + c.Command}
		}
		return stdout.Bytes(), c.failure(stdout.Bytes(), stderr.String())
	}
	return stdout.Bytes(), nil
}

func (c CLI) failure(stdout []byte, stderr string) *Failure {
	for _, b := range [][]byte{stdout, lastLine(stdout)} {
		var out contract.ErrorOutput
		if json.Unmarshal(b, &out) == nil && out.Error != "" {
			return &Failure{Message: out.Error}
		}
	}
	msg := strings.TrimPrefix(strings.TrimSpace(stderr), "Error: ")
	if msg == "" {
		msg = c.Command + " failed"
	}
	return &Failure{Message: msg}
}

func (c CLI) Ask(args ...string) ([]byte, error) { return c.exec(c.timeout(), args) }

func lastLine(b []byte) []byte {
	b = bytes.TrimSpace(b)
	if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
		return b[i+1:]
	}
	return b
}

func (c CLI) Within(limit time.Duration) CLI {
	c.limit = limit
	return c
}

func (c CLI) timeout() time.Duration {
	if c.limit != 0 {
		return c.limit
	}
	return Timeout
}

func (c CLI) answer(out any, args, trailing []string) error {
	return c.callWithin(c.timeout(), out, command(append(args, "--json"), trailing)...)
}

func (c CLI) perform(args, trailing []string) error {
	_, err := c.exec(c.timeout(), command(args, trailing))
	return err
}

func command(args, trailing []string) []string {
	if len(trailing) == 0 {
		return args
	}
	return append(append(args, "--"), trailing...)
}

func (c CLI) callWithin(limit time.Duration, out any, args ...string) error {
	stdout, err := c.exec(limit, args)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(stdout, out); err != nil {
		return &Failure{Message: fmt.Sprintf("%s answered something unexpected: %v", c.Command, err)}
	}
	return nil
}
