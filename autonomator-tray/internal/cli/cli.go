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
		var out errorOutput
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
	stdout, err := c.Exec(append(args, "--json")...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(stdout, out); err != nil {
		return &Failure{Message: fmt.Sprintf("%s answered something unexpected: %v", c.Command, err)}
	}
	return nil
}

func (c CLI) PendingNotifications() ([]Notification, error) {
	var out []Notification
	return out, c.call(&out, "notifications", "list", "--pending")
}

func (c CLI) Notifications(filter string, limit int) ([]Notification, error) {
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
	var out []Notification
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

func (c CLI) OpenNotification(id string) (ClickOutput, error) {
	var out ClickOutput
	return out, c.call(&out, "notifications", "open", id)
}

func (c CLI) OpenRun(id string) error {
	_, err := c.Exec("runs", "show", id, "--open")
	return err
}

func (c CLI) UpdateCheck() (UpdateOutput, error) {
	var out UpdateOutput
	return out, c.call(&out, "update", "--check")
}

func (c CLI) UpdateStatus() (UpdateStatus, error) {
	var out UpdateStatus
	return out, c.call(&out, "update", "status")
}

func (c CLI) ReleaseNotes(tag string) (Notes, error) {
	var out Notes
	args := []string{"update", "notes"}
	if tag != "" {
		args = append(args, tag)
	}
	return out, c.call(&out, args...)
}

func (c CLI) StartUpdate() (UpdateOutput, error) {
	var out UpdateOutput
	return out, c.call(&out, "update", "--detach")
}

func (c CLI) UpdateProgress() (UpdateProgress, error) {
	var out UpdateProgress
	return out, c.call(&out, "update", "progress")
}

func (c CLI) Status() (RunStatus, error) {
	var out RunStatus
	return out, c.call(&out, "status")
}

func (c CLI) StartScheduler() (RunningOutput, error) {
	var out RunningOutput
	return out, c.call(&out, "login-items", "start")
}

func (c CLI) StopApp() (RunningOutput, error) {
	var out RunningOutput
	return out, c.call(&out, "login-items", "stop")
}

func (c CLI) Paths() (Paths, error) {
	var out Paths
	return out, c.call(&out, "paths")
}
