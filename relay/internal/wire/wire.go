package wire

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
	"unicode"
)

const Protocol = 1

const maxMessage = 64 << 20

type Hello struct {
	App            string    `json:"app"`
	Version        string    `json:"version"`
	OS             string    `json:"os"`
	Protocol       int       `json:"protocol"`
	ReadOnly       bool      `json:"readOnly"`
	StartedAt      time.Time `json:"startedAt"`
	SchedulerAlive bool      `json:"schedulerAlive"`
}

type Request struct {
	ID      int            `json:"id"`
	Command string         `json:"command"`
	Args    map[string]any `json:"args,omitempty"`
}

type Response struct {
	ID       int             `json:"id"`
	ExitCode int             `json:"exitCode"`
	Output   json.RawMessage `json:"output,omitempty"`
	Error    string          `json:"error,omitempty"`
}

func (r Response) Err() error {
	if r.ExitCode == 0 {
		return nil
	}
	if why := Printable(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r.Error), "Error:"))); why != "" {
		return errors.New(why)
	}
	return fmt.Errorf("it failed (exit %d)", r.ExitCode)
}

type Message struct {
	Type           string    `json:"type"`
	Hello          *Hello    `json:"hello,omitempty"`
	Response       *Response `json:"response,omitempty"`
	Status         *Status   `json:"status,omitempty"`
	SchedulerAlive *bool     `json:"schedulerAlive,omitempty"`
}

type Status struct {
	Health   string      `json:"health"`
	Summary  string      `json:"summary,omitempty"`
	Busy     bool        `json:"busy"`
	Reasons  []Reason    `json:"reasons,omitempty"`
	Routines []RowStatus `json:"routines"`
	Hooks    []RowStatus `json:"hooks,omitempty"`
}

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

type LastRun struct {
	ID         string     `json:"id,omitempty"`
	Trigger    string     `json:"trigger,omitempty"`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Outcome    string     `json:"outcome,omitempty"`
	Reason     string     `json:"reason,omitempty"`
}

type Routine struct {
	Name         string `json:"name"`
	Kind         string `json:"kind,omitempty"`
	Description  string `json:"description,omitempty"`
	Enabled      bool   `json:"enabled"`
	ScheduleText string `json:"scheduleText,omitempty"`
}

type Hook struct {
	Name        string `json:"name"`
	Kind        string `json:"kind,omitempty"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
	On          On     `json:"on"`
}

type On struct {
	Stream string `json:"stream"`
	Type   string `json:"type,omitempty"`
	Label  string `json:"label,omitempty"`
}

func (o *On) UnmarshalJSON(b []byte) error {
	type plain On
	var v struct {
		plain
		Watcher string `json:"watcher"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*o = On(v.plain)
	o.Stream = cmp.Or(o.Stream, v.Watcher)
	return nil
}

type Runs struct {
	Runs []Run   `json:"runs"`
	More bool    `json:"more,omitempty"`
	Next *string `json:"next,omitempty"`
}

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

type RunDetail struct {
	Run
	Result  *Result  `json:"result,omitempty"`
	Program *Program `json:"program,omitempty"`
}

type Result struct {
	Text string `json:"text,omitempty"`
}

type Program struct {
	ExitCode int    `json:"exitCode"`
	Summary  string `json:"summary,omitempty"`
}

type Conn struct {
	in  *bufio.Scanner
	mu  sync.Mutex
	out io.Writer
}

func NewConn(r io.Reader, w io.Writer) *Conn {
	in := bufio.NewScanner(r)
	in.Buffer(make([]byte, 0, 64<<10), maxMessage+1)
	return &Conn{in: in, out: w}
}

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

func (c *Conn) Receive(v any) error {
	if !c.in.Scan() {
		if err := c.in.Err(); err != nil {
			return err
		}
		return io.EOF
	}
	return json.Unmarshal(c.in.Bytes(), v)
}

func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
