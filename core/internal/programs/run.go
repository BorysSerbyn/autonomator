package programs

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/procgroup"
)

const (
	ResultEnv  = "PA_RESULT"
	TriggerEnv = "PA_TRIGGER"
	ForEnv     = "PA_FOR"
	RunIDEnv   = "PA_RUN_ID"
	NotifyEnv  = "PA_NOTIFY"
	AppEnv     = "PA_APP"
	ConfigEnv  = "PA_CONFIG"
)

const notifyCap = 256 << 10

const DryRunFlag = "--dry-run"

const OutputCap = 64 << 10

var running sync.Map

func KillRunning() {
	running.Range(func(cmd, _ any) bool {
		procgroup.Signal(cmd.(*exec.Cmd), true)
		return true
	})
}

type Invocation struct {
	Executable string
	Checksum   string
	Args       []string
	Dir        string
	Env        []string
	Log        io.Writer
	Stdin      string
	Stdout     io.Writer
	Reports    bool
	StopGrace  time.Duration
}

type Execution struct {
	ExitCode        int      `json:"exitCode" desc:"ExitCode is the code it exited with (-1 when it was killed)."`
	Summary         string   `json:"summary,omitempty" desc:"Summary is the line it wrote to $PA_RESULT, if it wrote one."`
	Output          string   `json:"output,omitempty" desc:"Output is what it printed (stdout and stderr): all of it, or its first\nand last 32 KiB with what was left out marked between them."`
	OutputTruncated bool     `json:"outputTruncated,omitempty" desc:"OutputTruncated is true when it printed more than Output holds."`
	Clipped         string   `json:"clipped,omitempty" desc:"Clipped says so in words; set where a record is shown, never kept in it."`
	DryRun          bool     `json:"dryRun"`
	Checksum        string   `json:"checksum,omitempty" desc:"Checksum is the SHA-256 of the executable that ran."`
	NotifyLines     []string `json:"-"`
	Notified        []string `json:"notified,omitempty" desc:"Notified are the titles of the notifications it asked for and the app\nrecorded (\"would notify: <title>\" on a dry run, which records none)."`
	NotifyProblems  []string `json:"notifyProblems,omitempty" desc:"NotifyProblems are what was wrong with what it wrote to $PA_NOTIFY\n(a line that isn't a valid notification, those past the limit): none\nof them fails the run."`
}

var DisplayEnv = []string{"DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS", "XDG_SESSION_TYPE", "XDG_CURRENT_DESKTOP"}

func Environment(home, config string, vars map[string]string) []string {
	env := []string{"PATH=" + DefaultPath, "HOME=" + home, "TMPDIR=" + os.TempDir()}
	for _, k := range append(slices.Clone(DisplayEnv), systemEnv...) {
		if v, ok := os.LookupEnv(k); ok && v != "" {
			env = append(env, k+"="+v)
		}
	}
	env = append(env, ReachesTheApp(config)...)
	for k, v := range vars {
		env = append(env, k+"="+v)
	}
	return env
}

func ReachesTheApp(config string) (env []string) {
	if exe, err := os.Executable(); err == nil {
		env = append(env, AppEnv+"="+exe)
	}
	if config != "" {
		env = append(env, ConfigEnv+"="+config)
	}
	return env
}

var ErrChanged = errors.New("it isn't the one you trusted")

func Exec(ctx context.Context, inv Invocation) (*Execution, error) {
	if sum, err := Checksum(inv.Executable); err != nil {
		return nil, fmt.Errorf("its executable can't be read: %w", err)
	} else if sum != inv.Checksum {
		return nil, ErrChanged
	}
	env, resultPath, notifyPath := inv.Env, "", ""
	if inv.Reports {
		tmp, err := os.MkdirTemp("", "program-run-")
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		resultPath, notifyPath = filepath.Join(tmp, "result"), filepath.Join(tmp, "notify")
		env = append(slices.Clone(env), ResultEnv+"="+resultPath, NotifyEnv+"="+notifyPath)
	}

	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	out := &capped{log: inv.Log, limit: OutputCap}
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		_, _ = io.Copy(out, r)
	}()
	name, args := command(inv.Executable, inv.Args)
	cmd := exec.Command(name, args...)
	cmd.Dir = inv.Dir
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = w, w
	var outR, outW *os.File
	stdoutDone := make(chan struct{})
	close(stdoutDone)
	if inv.Stdout != nil {
		if outR, outW, err = os.Pipe(); err != nil {
			_ = r.Close()
			_ = w.Close()
			<-copied
			return nil, err
		}
		cmd.Stdout = outW
		stdoutDone = make(chan struct{})
		go func() {
			defer close(stdoutDone)
			_, _ = io.Copy(inv.Stdout, outR)
		}()
	}
	if inv.Stdin != "" {
		in, err := os.Open(inv.Stdin)
		if err != nil {
			_ = r.Close()
			_ = w.Close()
			<-copied
			return nil, err
		}
		defer func() { _ = in.Close() }()
		cmd.Stdin = in
	}
	startErr := procgroup.Start(cmd)
	_ = w.Close()
	if outW != nil {
		_ = outW.Close()
	}
	if startErr != nil {
		_ = r.Close()
		<-copied
		if outR != nil {
			_ = outR.Close()
			<-stdoutDone
		}
		return nil, fmt.Errorf("couldn't start it: %w", startErr)
	}
	running.Store(cmd, struct{}{})
	defer running.Delete(cmd)
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	var waitErr error
	stopped := false
	select {
	case waitErr = <-exited:
	case <-ctx.Done():
		stopped = true
		procgroup.Signal(cmd, false)
		select {
		case waitErr = <-exited:
		case <-time.After(cmp.Or(inv.StopGrace, DefaultStopGrace)):
			procgroup.Signal(cmd, true)
			waitErr = <-exited
		}
	}
	procgroup.Signal(cmd, true)
	select {
	case <-copied:
	case <-time.After(time.Second):
	}
	_ = r.Close()
	if outR != nil {
		select {
		case <-stdoutDone:
		case <-time.After(time.Second):
		}
		_ = outR.Close()
		<-stdoutDone
	}
	out.finish()

	res := &Execution{ExitCode: cmd.ProcessState.ExitCode(), Summary: summary(resultPath), NotifyLines: lines(notifyPath)}
	res.Output, res.OutputTruncated = out.text()
	if stopped {
		return res, fmt.Errorf("it was stopped: %w", context.Cause(ctx))
	}
	var exit *exec.ExitError
	switch {
	case waitErr == nil:
		return res, nil
	case errors.As(waitErr, &exit) && res.ExitCode >= 0:
		why := res.Summary
		if why == "" {
			why = lastLine(res.Output)
		}
		if why == "" {
			return res, fmt.Errorf("it exited with status %d", res.ExitCode)
		}
		return res, fmt.Errorf("it exited with status %d: %s", res.ExitCode, why)
	default:
		return res, fmt.Errorf("it ended abnormally: %w", waitErr)
	}
}

const summaryCap = 500

func summary(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	b, _ := io.ReadAll(io.LimitReader(f, 4<<10))
	for _, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			if r := []rune(line); len(r) > summaryCap {
				line = string(r[:summaryCap-1]) + "…"
			}
			return line
		}
	}
	return ""
}

func lines(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	b, _ := io.ReadAll(io.LimitReader(f, notifyCap))
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	line := strings.TrimSpace(lines[len(lines)-1])
	if r := []rune(line); len(r) > summaryCap {
		line = string(r[:summaryCap-1]) + "…"
	}
	return line
}

type capped struct {
	mu      sync.Mutex
	log     io.Writer
	limit   int
	head    bytes.Buffer
	tail    []byte
	skipped int64
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(p)
	half := c.limit / 2
	if room := half - c.head.Len(); room > 0 {
		take := min(room, len(p))
		c.head.Write(p[:take])
		if c.log != nil {
			_, _ = c.log.Write(p[:take])
		}
		p = p[take:]
	}
	if len(p) == 0 {
		return n, nil
	}
	if c.tail == nil && c.log != nil {
		fmt.Fprintf(c.log, "\n[output past %d KiB: its last %d KiB follow when it ends]\n", half>>10, half>>10)
	}
	c.tail = append(c.tail, p...)
	if over := len(c.tail) - half; over > 0 {
		c.skipped += int64(over)
		copy(c.tail, c.tail[over:])
		c.tail = c.tail[:half]
	}
	return n, nil
}

func (c *capped) gap() string {
	if c.skipped == 0 {
		return ""
	}
	return fmt.Sprintf("\n[… %d KiB of output left out …]\n", (c.skipped+1023)>>10)
}

func (c *capped) finish() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tail != nil && c.log != nil {
		_, _ = io.WriteString(c.log, c.gap())
		_, _ = c.log.Write(c.tail)
	}
}

func (c *capped) text() (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tail == nil {
		return c.head.String(), false
	}
	return c.head.String() + c.gap() + string(c.tail), c.skipped > 0
}
