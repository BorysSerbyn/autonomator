// Package wire is serve's protocol as the relay reads it: its framing, and
// only the fields the relay uses of what a core sends, named as contracts/
// names them (TestTypesMatchTheContracts checks it).
package wire

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Protocol is the serve protocol's version the relay speaks.
const Protocol = 1

const maxMessage = 64 << 20

// Hello is serve's first message.
type Hello struct {
	App            string    `json:"app"`
	Version        string    `json:"version"`
	OS             string    `json:"os"`
	Protocol       int       `json:"protocol"`
	ReadOnly       bool      `json:"readOnly"`
	StartedAt      time.Time `json:"startedAt"`
	SchedulerAlive bool      `json:"schedulerAlive"`
}

// Request is a CLI command for serve to run.
type Request struct {
	ID      int            `json:"id"`
	Command string         `json:"command"`
	Args    map[string]any `json:"args,omitempty"`
}

// Response answers the request with the same ID.
type Response struct {
	ID       int             `json:"id"`
	ExitCode int             `json:"exitCode"`
	Output   json.RawMessage `json:"output,omitempty"`
	Error    string          `json:"error,omitempty"`
}

// Err is why the command failed, in the core's words; nil when it succeeded.
func (r Response) Err() error {
	if r.ExitCode == 0 {
		return nil
	}
	if why := Printable(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r.Error), "Error:"))); why != "" {
		return errors.New(why)
	}
	return fmt.Errorf("it failed (exit %d)", r.ExitCode)
}

// Message is what serve sends: Type says which of its fields is set.
type Message struct {
	Type           string    `json:"type"`
	Hello          *Hello    `json:"hello,omitempty"`
	Response       *Response `json:"response,omitempty"`
	Status         *Status   `json:"status,omitempty"`
	SchedulerAlive *bool     `json:"schedulerAlive,omitempty"`
}

// Status is a core's run status, as serve --read-only sends it.
type Status struct {
	Health   string      `json:"health"`
	Summary  string      `json:"summary,omitempty"`
	Busy     bool        `json:"busy"`
	Reasons  []Reason    `json:"reasons,omitempty"`
	Routines []RowStatus `json:"routines"`
	Hooks    []RowStatus `json:"hooks,omitempty"`
}

// Reason is one thing making health error or attention, in the core's words.
type Reason struct {
	Text        string `json:"text"`
	Detail      string `json:"detail,omitempty"`
	Routine     string `json:"routine,omitempty"`
	Hook        bool   `json:"hook,omitempty"`
	Run         string `json:"run,omitempty"`
	Failed      bool   `json:"failed,omitempty"`
	Acknowledge bool   `json:"acknowledge,omitempty"`
	Gaps        bool   `json:"gaps,omitempty"`
}

// RowStatus is a routine's or a hook's entry in the status.
type RowStatus struct {
	Name      string     `json:"name"`
	Enabled   bool       `json:"enabled"`
	Health    string     `json:"health,omitempty"`
	Summary   string     `json:"summary,omitempty"`
	Problem   string     `json:"problem,omitempty"`
	NextRunAt *time.Time `json:"nextRunAt,omitempty"`
	LastRun   *LastRun   `json:"lastRun,omitempty"`
	Gaps      int        `json:"gaps,omitempty"`
	Running   bool       `json:"running,omitempty"`
}

// LastRun is a row's latest run.
type LastRun struct {
	ID         string     `json:"id,omitempty"`
	Trigger    string     `json:"trigger,omitempty"`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Outcome    string     `json:"outcome,omitempty"`
	Reason     string     `json:"reason,omitempty"`
}

// Routine is a row of `routines list`.
type Routine struct {
	Name         string `json:"name"`
	Kind         string `json:"kind,omitempty"`
	Description  string `json:"description,omitempty"`
	Enabled      bool   `json:"enabled"`
	ScheduleText string `json:"scheduleText,omitempty"`
}

// Hook is a row of `hooks list`.
type Hook struct {
	Name        string `json:"name"`
	Kind        string `json:"kind,omitempty"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
	On          On     `json:"on"`
}

// On is the event a hook runs on.
type On struct {
	Watcher string `json:"watcher"`
	Type    string `json:"type,omitempty"`
	Label   string `json:"label,omitempty"`
}

// Runs is a page of `runs`.
type Runs struct {
	Runs []Run   `json:"runs"`
	More bool    `json:"more,omitempty"`
	Next *string `json:"next,omitempty"`
}

// Run is a run as `runs` lists it.
type Run struct {
	ID         string     `json:"id"`
	Routine    string     `json:"routine"`
	Hook       bool       `json:"hook,omitempty"`
	Trigger    string     `json:"trigger,omitempty"`
	For        *time.Time `json:"for,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Outcome    string     `json:"outcome,omitempty"`
	Reason     string     `json:"reason,omitempty"`
}

// RunDetail is a run as `runs show` has it: its outcome, reason and result,
// never its tool calls, logs or files.
type RunDetail struct {
	Run
	Result  *Result  `json:"result,omitempty"`
	Program *Program `json:"program,omitempty"`
}

// Result is an LLM run's final text.
type Result struct {
	Text string `json:"text,omitempty"`
}

// Program is how a program's run ended.
type Program struct {
	ExitCode int    `json:"exitCode"`
	Summary  string `json:"summary,omitempty"`
}

// Conn is newline-delimited JSON both ways.
type Conn struct {
	in  *bufio.Scanner
	mu  sync.Mutex
	out io.Writer
}

// NewConn reads messages from r and writes them to w.
func NewConn(r io.Reader, w io.Writer) *Conn {
	in := bufio.NewScanner(r)
	in.Buffer(make([]byte, 0, 64<<10), maxMessage+1)
	return &Conn{in: in, out: w}
}

// Send writes one message.
func (c *Conn) Send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.out.Write(append(b, '\n'))
	return err
}

// Receive reads one message into v; io.EOF when the other end is gone.
func (c *Conn) Receive(v any) error {
	if !c.in.Scan() {
		if err := c.in.Err(); err != nil {
			return err
		}
		return io.EOF
	}
	return json.Unmarshal(c.in.Bytes(), v)
}

// Printable is s without control characters, for text a core sent.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
