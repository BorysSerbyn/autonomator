package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

var Timeout = 2 * time.Minute

type CLI struct {
	Path    string
	Command string
}

type Failure struct{ Message string }

func (f *Failure) Error() string { return f.Message }

func (c CLI) Exec(args ...string) ([]byte, error) {
	return c.exec(Timeout, args)
}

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

func lastLine(b []byte) []byte {
	b = bytes.TrimSpace(b)
	if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
		return b[i+1:]
	}
	return b
}

func (c CLI) call(out any, args ...string) error {
	return c.callWithin(Timeout, out, args...)
}

func (c CLI) callWithin(limit time.Duration, out any, args ...string) error {
	stdout, err := c.exec(limit, append(args, "--json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(stdout, out); err != nil {
		return &Failure{Message: fmt.Sprintf("%s answered something unexpected: %v", c.Command, err)}
	}
	return nil
}

func (c CLI) PendingNotifications() ([]contract.ListedNotification, error) {
	var out []contract.ListedNotification
	return out, c.call(&out, "notifications", "list", "--pending")
}

func (c CLI) Notifications(filter string, limit int) ([]contract.ListedNotification, error) {
	args := []string{"notifications", "list"}
	switch filter {
	case "":
	case "waiting":
		args = append(args, "--waiting")
	default:
		args = append(args, "--source", filter)
	}
	if limit > 0 {
		args = append(args, "--limit", strconv.Itoa(limit))
	}
	var out []contract.ListedNotification
	return out, c.call(&out, args...)
}

func (c CLI) Acknowledge(ids ...string) error {
	args := append([]string{"notifications", "ack"}, ids...)
	if len(ids) == 0 {
		args = append(args, "--all")
	}
	var out map[string]any
	return c.call(&out, args...)
}

func (c CLI) MarkDelivered(ids []string) error {
	_, err := c.Exec(append([]string{"notifications", "delivered"}, ids...)...)
	return err
}

func (c CLI) OpenNotification(id string) (contract.ClickOutput, error) {
	var out contract.ClickOutput
	return out, c.call(&out, "notifications", "open", id)
}

func (c CLI) OpenRun(id string) error {
	_, err := c.Exec("runs", "show", id, "--open")
	return err
}

func (c CLI) UpdateCheck() (contract.UpdateOutput, error) {
	var out contract.UpdateOutput
	return out, c.call(&out, "update", "--check")
}

func (c CLI) UpdateStatus() (contract.UpdateStatus, error) {
	var out contract.UpdateStatus
	return out, c.call(&out, "update", "status")
}

func (c CLI) ReleaseNotes(tag string) (contract.NotesOutput, error) {
	var out contract.NotesOutput
	args := []string{"update", "notes"}
	if tag != "" {
		args = append(args, tag)
	}
	return out, c.call(&out, args...)
}

func (c CLI) StartUpdate() (contract.UpdateOutput, error) {
	var out contract.UpdateOutput
	return out, c.call(&out, "update", "--detach")
}

func (c CLI) UpdateProgress() (contract.UpdateProgress, error) {
	var out contract.UpdateProgress
	return out, c.call(&out, "update", "progress")
}

func (c CLI) Status() (contract.RunStatus, error) {
	var out contract.RunStatus
	return out, c.call(&out, "status")
}

func (c CLI) StartScheduler() (contract.RunningOutput, error) {
	var out contract.RunningOutput
	return out, c.call(&out, "login-items", "start")
}

func (c CLI) StopApp() (contract.RunningOutput, error) {
	var out contract.RunningOutput
	return out, c.call(&out, "login-items", "stop")
}

func (c CLI) Paths() (contract.PathsOutput, error) {
	var out contract.PathsOutput
	return out, c.call(&out, "paths")
}
